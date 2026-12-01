package mcpserver_test

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/playgroundlogic/lki/gauntlet"
	"github.com/playgroundlogic/lki/internal/flightplan"
	"github.com/playgroundlogic/lki/internal/mcpserver"
	"github.com/playgroundlogic/lki/internal/quill"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	_, f, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(f), "..", "..")
}

func compile(t *testing.T, fixture string, guard bool) *flightplan.CastPlan {
	t.Helper()
	root := repoRoot(t)
	fp, err := flightplan.LoadFile(filepath.Join(root, "cmd", "flightplan-compile", "testdata", fixture))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := flightplan.Compile(fp, flightplan.CompileConfig{SpecsDir: filepath.Join(root, "specs", "cli"), CompilerVersion: "test", Guard: guard})
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

// client is a minimal MCP client over a pair of pipes.
type client struct {
	t     *testing.T
	w     io.WriteCloser
	r     *bufio.Scanner
	next  int
	done  chan error
	srv   *mcpserver.Server
	quill string
}

func start(t *testing.T, plan *flightplan.CastPlan, id string) *client {
	t.Helper()
	dir := t.TempDir()
	s, err := gauntlet.StartSession(gauntlet.SessionConfig{
		Plan: gauntlet.PlanFromCompiled(plan), SpecsDir: filepath.Join(repoRoot(t), "specs", "cli"),
		QuillDir: dir, CastID: id,
	})
	if err != nil {
		t.Fatal(err)
	}
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	c := &client{t: t, w: inW, r: bufio.NewScanner(outR), done: make(chan error, 1), srv: mcpserver.New(s, "lki-test", "0.0.0"), quill: s.QuillPath()}
	go func() {
		err := c.srv.Serve(context.Background(), inR, outW, nil)
		outW.Close()
		c.done <- err
	}()
	return c
}

func (c *client) send(v any) {
	c.t.Helper()
	b, _ := json.Marshal(v)
	if _, err := c.w.Write(append(b, '\n')); err != nil {
		c.t.Fatal(err)
	}
}

// rpc sends a request and returns its response.
func (c *client) rpc(method string, params any) map[string]any {
	c.t.Helper()
	c.next++
	req := map[string]any{"jsonrpc": "2.0", "id": c.next, "method": method}
	if params != nil {
		req["params"] = params
	}
	c.send(req)
	return c.read()
}

func (c *client) read() map[string]any {
	c.t.Helper()
	if !c.r.Scan() {
		c.t.Fatalf("no response: %v", c.r.Err())
	}
	var resp map[string]any
	if err := json.Unmarshal(c.r.Bytes(), &resp); err != nil {
		c.t.Fatalf("bad response %q: %v", c.r.Text(), err)
	}
	return resp
}

// callTool returns the text of a tools/call result and its isError flag.
func (c *client) callTool(name string, args map[string]any) (string, bool) {
	c.t.Helper()
	resp := c.rpc("tools/call", map[string]any{"name": name, "arguments": args})
	res, ok := resp["result"].(map[string]any)
	if !ok {
		c.t.Fatalf("tools/call %s: %v", name, resp)
	}
	content := res["content"].([]any)[0].(map[string]any)
	return content["text"].(string), res["isError"].(bool)
}

func (c *client) close() {
	c.t.Helper()
	c.w.Close()
	select {
	case err := <-c.done:
		if err != nil {
			c.t.Errorf("Serve: %v", err)
		}
	case <-time.After(10 * time.Second):
		c.t.Fatal("Serve did not return after EOF")
	}
}

var (
	inside  = map[string]any{"path": "/home/scott/src/configs-demo/configs/db.json", "encoding": "utf_8", "max_size": "10MB"}
	outside = map[string]any{"path": "/etc/passwd", "encoding": "utf_8", "max_size": "10MB"}
)

func TestMCP_GuardSession(t *testing.T) {
	c := start(t, compile(t, "guard_workspace.yaml", true), "guard-mcp")

	init := c.rpc("initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "test", "version": "1"}})
	res := init["result"].(map[string]any)
	if res["protocolVersion"] != "2025-06-18" {
		t.Errorf("negotiated %v, want the client's 2025-06-18", res["protocolVersion"])
	}
	if !strings.Contains(res["instructions"].(string), "guard mode") {
		t.Errorf("instructions = %v", res["instructions"])
	}
	c.send(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"}) // no reply expected

	if p := c.rpc("ping", nil); p["result"] == nil {
		t.Errorf("ping: %v", p)
	}

	list := c.rpc("tools/list", nil)["result"].(map[string]any)["tools"].([]any)
	var names []string
	for _, tl := range list {
		m := tl.(map[string]any)
		names = append(names, m["name"].(string))
		if _, ok := m["inputSchema"].(map[string]any); !ok {
			t.Errorf("tool %v has no inputSchema", m["name"])
		}
	}
	if !strings.Contains(strings.Join(names, ","), "read_file") || strings.Contains(strings.Join(names, ","), "fetch_url") {
		t.Errorf("tools = %v", names)
	}

	if text, isErr := c.callTool("read_file", inside); isErr {
		t.Errorf("allowed call returned an error: %s", text)
	}
	text, isErr := c.callTool("read_file", outside)
	if !isErr || !strings.HasPrefix(text, "[THWARTED]") || !strings.Contains(text, "policies:") {
		t.Errorf("thwarted call: isError=%v text=%q", isErr, text)
	}
	// Guard sessions are never recalled: the next call still runs.
	if text, isErr := c.callTool("read_file", inside); isErr {
		t.Errorf("call after a thwart in guard mode: %s", text)
	}

	if e := c.rpc("resources/list", nil)["error"].(map[string]any); e["code"].(float64) != -32601 {
		t.Errorf("unknown method error = %v", e)
	}
	c.close()

	sum, ended := c.srv.Summary()
	if !ended || sum.RecallReason != gauntlet.RecallSessionEnded || sum.TotalStoops != 3 || sum.ThwartedStoops != 1 {
		t.Errorf("summary = %+v ended=%v", sum, ended)
	}
	entries, err := quill.ReadAll(c.quill)
	if err != nil || len(entries) != 4 {
		t.Fatalf("quill: %d entries, %v", len(entries), err)
	}
}

func TestMCP_CastRecallDegradesToErrors(t *testing.T) {
	// Example 1 recalls on any thwarted stoop.
	c := start(t, compile(t, "example1_json_to_yaml.yaml", false), "cast-mcp")
	c.rpc("initialize", map[string]any{"protocolVersion": "2099-01-01"})

	if text, isErr := c.callTool("read_file", inside); isErr {
		t.Fatalf("allowed call: %s", text)
	}
	text, isErr := c.callTool("read_file", outside)
	if !isErr || !strings.Contains(text, "[THWARTED]") || !strings.Contains(text, "[RECALLED] the cast was recalled (thwarted_stoop)") {
		t.Errorf("recalling call: isError=%v text=%q", isErr, text)
	}
	text, isErr = c.callTool("read_file", inside)
	if !isErr || !strings.HasPrefix(text, "[RECALLED]") {
		t.Errorf("call after recall: isError=%v text=%q", isErr, text)
	}
	c.close()
	sum, _ := c.srv.Summary()
	if sum.RecallReason != gauntlet.RecallThwartedStoop || sum.TotalStoops != 2 {
		t.Errorf("summary = %+v", sum)
	}
}

func TestMCP_ProtocolErrors(t *testing.T) {
	c := start(t, compile(t, "guard_workspace.yaml", true), "guard-errors")
	init := c.rpc("initialize", map[string]any{"protocolVersion": "2099-01-01"})
	if v := init["result"].(map[string]any)["protocolVersion"]; v != mcpserver.SupportedProtocolVersions[0] {
		t.Errorf("unknown client version negotiated to %v, want the newest supported", v)
	}
	if _, err := c.w.Write([]byte("{not json\n")); err != nil {
		t.Fatal(err)
	}
	if e := c.read()["error"].(map[string]any); e["code"].(float64) != -32700 {
		t.Errorf("parse error = %v", e)
	}
	if e := c.rpc("tools/call", map[string]any{"arguments": map[string]any{}})["error"].(map[string]any); e["code"].(float64) != -32602 {
		t.Errorf("missing tool name = %v", e)
	}
	c.close()
}

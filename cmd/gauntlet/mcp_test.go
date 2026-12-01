package main

import (
	"bufio"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/playgroundlogic/lki/internal/flightplan"
	"github.com/playgroundlogic/lki/internal/quill"
)

// #57: `gauntlet mcp` serves a guard session over real stdio, with the
// resolver executing allowed calls.
func TestMCPSubcommand_EndToEnd(t *testing.T) {
	root := repoRoot(t)
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "note.txt"), []byte("hello from the workspace\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fp, err := flightplan.LoadFile(filepath.Join(root, "cmd", "flightplan-compile", "testdata", "guard_workspace.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := fp.OverrideWorkspace(ws); err != nil {
		t.Fatal(err)
	}
	plan, err := flightplan.Compile(fp, flightplan.CompileConfig{SpecsDir: filepath.Join(root, "specs", "cli"), CompilerVersion: "test", Guard: true})
	if err != nil {
		t.Fatal(err)
	}
	data, err := flightplan.EmitCastPlan(plan, flightplan.EmitYAML)
	if err != nil {
		t.Fatal(err)
	}
	planPath := filepath.Join(t.TempDir(), "guard.yaml")
	if err := os.WriteFile(planPath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	quillDir := t.TempDir()

	cmd := exec.Command("go", "run", "./cmd/gauntlet/", "mcp", "--plan", planPath,
		"--specs-dir", filepath.Join(root, "specs", "cli"), "--quill-dir", quillDir, "--session-id", "guard-e2e")
	cmd.Dir = root
	var stderr strings.Builder
	cmd.Stderr = &stderr
	stdin, _ := cmd.StdinPipe()
	stdout, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	id := 0
	rpc := func(method string, params any) map[string]any {
		t.Helper()
		id++
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
		if _, err := stdin.Write(append(b, '\n')); err != nil {
			t.Fatal(err)
		}
		if !sc.Scan() {
			t.Fatalf("no response to %s; stderr:\n%s", method, stderr.String())
		}
		var resp map[string]any
		if err := json.Unmarshal(sc.Bytes(), &resp); err != nil {
			t.Fatalf("stdout carried a non-protocol line %q: %v", sc.Text(), err)
		}
		return resp
	}

	rpc("initialize", map[string]any{"protocolVersion": "2025-11-25", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "e2e", "version": "1"}})
	stdin.Write([]byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n"))
	if tools := rpc("tools/list", map[string]any{})["result"].(map[string]any)["tools"].([]any); len(tools) == 0 {
		t.Fatal("no tools listed")
	}
	call := func(args map[string]any) (string, bool) {
		res := rpc("tools/call", map[string]any{"name": "read_file", "arguments": args})["result"].(map[string]any)
		return res["content"].([]any)[0].(map[string]any)["text"].(string), res["isError"].(bool)
	}
	text, isErr := call(map[string]any{"path": filepath.Join(ws, "note.txt"), "encoding": "utf_8", "max_size": "1MB"})
	if isErr || !strings.Contains(text, "hello from the workspace") {
		t.Errorf("allowed read: isError=%v text=%q", isErr, text)
	}
	text, isErr = call(map[string]any{"path": "/etc/passwd", "encoding": "utf_8", "max_size": "1MB"})
	if !isErr || !strings.HasPrefix(text, "[THWARTED]") {
		t.Errorf("thwarted read: isError=%v text=%q", isErr, text)
	}

	stdin.Close()
	waited := make(chan error, 1)
	go func() { waited <- cmd.Wait() }()
	select {
	case err := <-waited:
		if err != nil {
			t.Fatalf("gauntlet mcp exited with %v; stderr:\n%s", err, stderr.String())
		}
	case <-time.After(60 * time.Second):
		cmd.Process.Kill()
		t.Fatal("gauntlet mcp did not exit after stdin closed")
	}
	entries, err := quill.ReadAll(filepath.Join(quillDir, "guard-e2e.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	last := entries[len(entries)-1]
	if len(entries) != 3 || last.CastSummary == nil || last.CastSummary.RecallReason != "session_ended" {
		t.Errorf("quill: %d entries, last %+v", len(entries), last.CastSummary)
	}
	if !strings.Contains(stderr.String(), "session guard-e2e ended: session_ended") {
		t.Errorf("stderr:\n%s", stderr.String())
	}
}

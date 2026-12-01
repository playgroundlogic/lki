// Package mcpserver serves a Surface A session over the Model Context
// Protocol (MCP), stdio transport: newline-delimited JSON-RPC 2.0 (#57).
//
// It is Tier 3 of the integration contract: any MCP-capable framework gets
// LKI policy enforcement and audit with no adapter. tools/list serves the
// session's ToolManifest and tools/call goes through Stoop, so every call
// is policy-checked and quilled. One connection is one session.
//
// Guard mode is the clean fit: policy and audit on every call, no
// lifecycle. Cast mode degrades as the contract describes (Q2): once the
// cast is recalled the session is ended and every later tools/call is a
// tool error carrying the recall reason. MCP carries no model usage, so a
// cast's token or cost budget can't be enforced over it.
//
// The server implements the subset of MCP a tool server needs:
// initialize, ping, tools/list and tools/call, plus the
// notifications/initialized and notifications/cancelled notifications. It
// adds no dependency.
package mcpserver

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/playgroundlogic/lki/gauntlet"
)

// SupportedProtocolVersions lists the MCP revisions this server speaks,
// newest first. initialize echoes the client's version when it is listed
// and otherwise offers the newest.
var SupportedProtocolVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

// Server serves one Surface A session over MCP.
type Server struct {
	session *gauntlet.Session
	name    string
	version string

	ended   bool
	summary gauntlet.SessionSummary
	recall  gauntlet.RecallReason
}

// New returns a server for session. name and version identify the server
// in the initialize response.
func New(session *gauntlet.Session, name, version string) *Server {
	return &Server{session: session, name: name, version: version}
}

// Summary returns the session summary once the session has ended (after
// a recall, or when Serve returns).
func (s *Server) Summary() (gauntlet.SessionSummary, bool) { return s.summary, s.ended }

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// JSON-RPC 2.0 error codes.
const (
	codeParse          = -32700
	codeInvalidRequest = -32600
	codeMethodNotFound = -32601
	codeInvalidParams  = -32602
)

// Serve reads requests from r and writes responses to w until r reaches
// EOF or ctx is cancelled, then ends the session (if a recall hasn't
// already) with endReason, or the session's default when endReason is
// empty. Requests are handled one at a time, in order.
func (s *Server) Serve(ctx context.Context, r io.Reader, w io.Writer, endReason func() gauntlet.RecallReason) error {
	lines := make(chan []byte)
	readErr := make(chan error, 1)
	done := make(chan struct{})
	defer close(done)
	go func() {
		defer close(lines)
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
		for sc.Scan() {
			select {
			case lines <- append([]byte(nil), sc.Bytes()...):
			case <-done:
				return
			}
		}
		readErr <- sc.Err()
	}()

	enc := json.NewEncoder(w)
	var serveErr error
loop:
	for {
		select {
		case <-ctx.Done():
			break loop
		case line, ok := <-lines:
			if !ok {
				select {
				case serveErr = <-readErr:
				default:
				}
				break loop
			}
			if len(strings.TrimSpace(string(line))) == 0 {
				continue
			}
			if resp := s.handle(line); resp != nil {
				if err := enc.Encode(resp); err != nil {
					serveErr = fmt.Errorf("write response: %w", err)
					break loop
				}
			}
		}
	}

	if !s.ended {
		reason := gauntlet.RecallReason("")
		if endReason != nil {
			reason = endReason()
		}
		s.end(reason)
	}
	return serveErr
}

func (s *Server) end(reason gauntlet.RecallReason) {
	sum, err := gauntlet.EndSession(s.session, reason)
	if err == nil {
		s.summary = sum
	}
	s.ended = true
}

// handle processes one message and returns the response, or nil for a
// notification.
func (s *Server) handle(line []byte) *response {
	if t := strings.TrimSpace(string(line)); strings.HasPrefix(t, "[") {
		return &response{JSONRPC: "2.0", ID: json.RawMessage("null"),
			Error: &rpcError{codeInvalidRequest, "batch requests are not supported"}}
	}
	var req request
	if err := json.Unmarshal(line, &req); err != nil {
		return &response{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{codeParse, "parse error: " + err.Error()}}
	}
	isNotification := len(req.ID) == 0 || string(req.ID) == "null"
	if req.JSONRPC != "2.0" || req.Method == "" {
		if isNotification {
			return nil
		}
		return &response{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{codeInvalidRequest, "not a JSON-RPC 2.0 request"}}
	}
	if isNotification {
		// notifications/initialized, notifications/cancelled and any
		// other notification need no reply.
		return nil
	}

	result, rerr := s.dispatch(req)
	resp := &response{JSONRPC: "2.0", ID: req.ID}
	if rerr != nil {
		resp.Error = rerr
	} else {
		resp.Result = result
	}
	return resp
}

func (s *Server) dispatch(req request) (any, *rpcError) {
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &p)
		version := SupportedProtocolVersions[0]
		for _, v := range SupportedProtocolVersions {
			if v == p.ProtocolVersion {
				version = v
			}
		}
		mode := "cast"
		if s.session.IsGuard() {
			mode = "guard"
		}
		return map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
			"serverInfo":      map[string]any{"name": s.name, "version": s.version},
			"instructions": fmt.Sprintf("LKI gauntlet, %s mode (session %s). Every tool call is checked against Cedar policy and recorded in an audit log; a denied call returns a tool error naming the policy.",
				mode, s.session.CastID()),
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": s.tools()}, nil
	case "tools/call":
		var p struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil || p.Name == "" {
			return nil, &rpcError{codeInvalidParams, "tools/call needs a tool name and an arguments object"}
		}
		return s.call(p.Name, p.Arguments), nil
	}
	return nil, &rpcError{codeMethodNotFound, "method not found: " + req.Method}
}

func (s *Server) tools() []map[string]any {
	if s.ended {
		return []map[string]any{}
	}
	defs := gauntlet.ToolManifest(s.session)
	sort.Slice(defs, func(i, j int) bool { return defs[i].Name < defs[j].Name })
	out := make([]map[string]any, 0, len(defs))
	for _, d := range defs {
		schema := d.InputSchema
		if schema == nil {
			schema = map[string]any{"type": "object"}
		}
		out = append(out, map[string]any{"name": d.Name, "description": d.Description, "inputSchema": schema})
	}
	return out
}

// toolResult is an MCP CallToolResult.
func toolResult(text string, isError bool) map[string]any {
	return map[string]any{
		"content": []map[string]any{{"type": "text", "text": text}},
		"isError": isError,
	}
}

func (s *Server) call(name string, args map[string]any) map[string]any {
	if s.ended {
		return toolResult(fmt.Sprintf("[RECALLED] the cast was recalled (%s); it accepts no further tool calls", s.recall), true)
	}
	if args == nil {
		args = map[string]any{}
	}
	out, err := gauntlet.Stoop(s.session, name, args)
	if err != nil {
		return toolResult("[ERROR] "+err.Error(), true)
	}

	var text string
	isError := true
	switch {
	case out.Decision == gauntlet.Rejected:
		text = "[REJECTED] " + out.RejectReason
	case out.Decision == gauntlet.Thwarted:
		text = "[THWARTED] " + out.ThwartReason
		if len(out.ThwartPolicies) > 0 {
			text += " (policies: " + strings.Join(out.ThwartPolicies, ", ") + ")"
		}
	case out.ExecutionError != "":
		text = "[EXECUTION FAILED] " + out.ExecutionError
	default:
		text, isError = formatResult(out.Result), false
	}

	if out.SessionStatus == gauntlet.Recalled {
		s.recall = out.RecallReason
		s.end(out.RecallReason)
		text += fmt.Sprintf("\n[RECALLED] the cast was recalled (%s); it accepts no further tool calls", out.RecallReason)
	}
	return toolResult(text, isError)
}

// formatResult renders an intent result as text: strings as they are,
// anything else as JSON.
func formatResult(result any) string {
	switch v := result.(type) {
	case nil:
		return "done"
	case string:
		return v
	}
	b, err := json.Marshal(result)
	if err != nil {
		return fmt.Sprintf("%v", result)
	}
	return string(b)
}

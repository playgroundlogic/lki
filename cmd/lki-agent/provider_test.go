package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/bedrock"
	"github.com/anthropics/anthropic-sdk-go/option"

	"github.com/playgroundlogic/lki/gauntlet"
	"github.com/playgroundlogic/lki/internal/quill"
)

// Tests for #109: Bedrock provider, verbatim replay, refusal handling.

// fakeMessagesAPI serves canned Messages API responses and records request bodies.
type fakeMessagesAPI struct {
	mu        sync.Mutex
	responses []string
	bodies    []map[string]any
	paths     []string
}

func (f *fakeMessagesAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	raw, _ := io.ReadAll(r.Body)
	var body map[string]any
	json.Unmarshal(raw, &body)
	f.bodies = append(f.bodies, body)
	f.paths = append(f.paths, r.URL.Path)
	i := len(f.bodies) - 1
	if i >= len(f.responses) {
		i = len(f.responses) - 1
	}
	w.Header().Set("Content-Type", "application/json")
	io.WriteString(w, f.responses[i])
}

const thinkingToolUse = `{"id":"msg_1","type":"message","role":"assistant","model":"m",
 "content":[{"type":"thinking","thinking":"","signature":"sig-keep-me"},
            {"type":"tool_use","id":"tu1","name":"read_file","input":{"path":"/home/scott/src/configs-demo/configs/db.json","encoding":"utf_8","max_size":"10MB"}}],
 "stop_reason":"tool_use","stop_sequence":null,
 "usage":{"input_tokens":100,"output_tokens":20,"cache_creation_input_tokens":0,"cache_read_input_tokens":0}}`

const endTurn = `{"id":"msg_2","type":"message","role":"assistant","model":"m",
 "content":[{"type":"text","text":"Done."}],"stop_reason":"end_turn","stop_sequence":null,
 "usage":{"input_tokens":150,"output_tokens":5,"cache_creation_input_tokens":0,"cache_read_input_tokens":0}}`

const refusal = `{"id":"msg_3","type":"message","role":"assistant","model":"m","content":[],
 "stop_reason":"refusal","stop_sequence":null,"stop_details":{"type":"refusal","category":"cyber","explanation":"x"},
 "usage":{"input_tokens":40,"output_tokens":0,"cache_creation_input_tokens":0,"cache_read_input_tokens":0}}`

func firstPartyLLM(t *testing.T, srv *httptest.Server) *AnthropicLLM {
	c := anthropic.NewClient(option.WithBaseURL(srv.URL), option.WithAPIKey("test-key"), option.WithMaxRetries(0))
	return &AnthropicLLM{messages: &c.Messages, modelID: func(m string) string { return m }}
}

func runFake(t *testing.T, llm LLM, cfg RunConfig) gauntlet.SessionSummary {
	t.Helper()
	plan := compilePlan(t, "example1_json_to_yaml.yaml")
	cfg.SpecsDir = filepath.Join(repoRoot(t), "specs", "cli")
	cfg.QuillDir = t.TempDir()
	cfg.CastID = "provider"
	sum, err := RunCast(context.Background(), gauntlet.PlanFromCompiled(plan), llm, cfg)
	if err != nil {
		t.Fatalf("RunCast: %v", err)
	}
	return sum
}

func TestBedrockModelID(t *testing.T) {
	for in, want := range map[string]string{
		"claude-sonnet-5-5":               "anthropic.claude-sonnet-5-5",
		"anthropic.claude-sonnet-5-5":     "anthropic.claude-sonnet-5-5",
		"us.anthropic.claude-sonnet-5-5":  "us.anthropic.claude-sonnet-5-5",
		"arn:aws:bedrock:us-east-1:1:x/y": "arn:aws:bedrock:us-east-1:1:x/y",
	} {
		if got := BedrockModelID(in); got != want {
			t.Errorf("BedrockModelID(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAssistantTurnsReplayedVerbatim(t *testing.T) {
	api := &fakeMessagesAPI{responses: []string{thinkingToolUse, endTurn}}
	srv := httptest.NewServer(api)
	defer srv.Close()

	sum := runFake(t, firstPartyLLM(t, srv), RunConfig{})
	if sum.TotalStoops != 1 || sum.RecallReason != gauntlet.RecallAgentComplete {
		t.Fatalf("summary %+v", sum)
	}
	if len(api.bodies) != 2 {
		t.Fatalf("requests = %d, want 2", len(api.bodies))
	}
	second := api.bodies[1]
	if mt, _ := second["max_tokens"].(float64); mt != defaultMaxTokens {
		t.Errorf("max_tokens = %v, want %d", second["max_tokens"], defaultMaxTokens)
	}
	msgs, _ := second["messages"].([]any)
	if len(msgs) < 2 {
		t.Fatalf("second request has %d messages", len(msgs))
	}
	assistant, _ := json.Marshal(msgs[1])
	for _, want := range []string{`"type":"thinking"`, `"signature":"sig-keep-me"`, `"type":"tool_use"`} {
		if !strings.Contains(string(assistant), want) {
			t.Errorf("replayed assistant turn lacks %s: %s", want, assistant)
		}
	}
}

func TestRefusalEndsCast(t *testing.T) {
	api := &fakeMessagesAPI{responses: []string{refusal}}
	srv := httptest.NewServer(api)
	defer srv.Close()

	sum := runFake(t, firstPartyLLM(t, srv), RunConfig{})
	if sum.RecallReason != gauntlet.RecallModelRefusal || sum.TotalStoops != 0 {
		t.Errorf("summary %+v, want model_refusal with no stoops", sum)
	}
	if sum.Usage.InputTokens != 40 {
		t.Errorf("refusal turn usage not reported: %+v", sum.Usage)
	}
}

func TestBedrockProviderUsesMantleWithBedrockModelID(t *testing.T) {
	api := &fakeMessagesAPI{responses: []string{endTurn}}
	srv := httptest.NewServer(api)
	defer srv.Close()

	llm, err := newBedrockLLM(context.Background(),
		bedrock.MantleClientConfig{AWSRegion: "us-east-1", BaseURL: srv.URL, SkipAuth: true}, option.WithMaxRetries(0))
	if err != nil {
		t.Fatal(err)
	}
	runFake(t, llm, RunConfig{Price: Price{InputPerMTok: 1, OutputPerMTok: 1}, RequireExplicitPrice: true})
	if len(api.bodies) != 1 {
		t.Fatalf("requests = %d", len(api.bodies))
	}
	if got := api.bodies[0]["model"]; got != "anthropic.claude-sonnet-5-5" {
		t.Errorf("model sent to Bedrock = %v, want anthropic.claude-sonnet-5-5", got)
	}
	if !strings.HasSuffix(api.paths[0], "/v1/messages") {
		t.Errorf("request path = %s", api.paths[0])
	}
}

func TestBedrockCurrencyBudgetNeedsExplicitPrice(t *testing.T) {
	fake := NewFakeLLM(nil)
	plan := compilePlan(t, "example1_json_to_yaml.yaml") // tokens: 50¢
	_, err := RunCast(context.Background(), gauntlet.PlanFromCompiled(plan), fake, RunConfig{
		SpecsDir: filepath.Join(repoRoot(t), "specs", "cli"), QuillDir: t.TempDir(), RequireExplicitPrice: true,
	})
	if err == nil || len(fake.Models) != 0 {
		t.Fatalf("err=%v model calls=%d; want an error before any call", err, len(fake.Models))
	}
}

func TestFirstRequestOpensWithUserTurn(t *testing.T) {
	api := &fakeMessagesAPI{responses: []string{endTurn}}
	srv := httptest.NewServer(api)
	defer srv.Close()
	runFake(t, firstPartyLLM(t, srv), RunConfig{})
	msgs, _ := api.bodies[0]["messages"].([]any)
	if len(msgs) == 0 {
		t.Fatal("first request has no messages")
	}
	if role := msgs[0].(map[string]any)["role"]; role != "user" {
		t.Errorf("first message role = %v, want user", role)
	}
}

func TestLLMErrorStillWritesCastSummary(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		io.WriteString(w, `{"type":"error","error":{"type":"not_found_error","message":"The model does not exist"}}`)
	}))
	defer srv.Close()
	plan := compilePlan(t, "example1_json_to_yaml.yaml")
	dir := t.TempDir()
	_, err := RunCast(context.Background(), gauntlet.PlanFromCompiled(plan), firstPartyLLM(t, srv), RunConfig{
		CastID: "llmerr", SpecsDir: filepath.Join(repoRoot(t), "specs", "cli"), QuillDir: dir,
	})
	if err == nil {
		t.Fatal("expected the API error to be returned")
	}
	entries, err := quill.ReadAll(filepath.Join(dir, "llmerr.jsonl"))
	if err != nil || len(entries) == 0 {
		t.Fatalf("quill empty after an LLM error: %v", err)
	}
	last := entries[len(entries)-1]
	if last.CastSummary == nil || last.CastSummary.RecallReason != string(gauntlet.RecallAgentError) {
		t.Errorf("last entry %+v, want a cast summary with agent_error", last.CastSummary)
	}
}

func TestBedrockInferenceProfileID(t *testing.T) {
	for _, c := range []struct{ model, scope, want string }{
		{"claude-sonnet-5-5", "us", "us.anthropic.claude-sonnet-5-5"},
		{"claude-sonnet-5-5", "global", "global.anthropic.claude-sonnet-5-5"},
		{"us.anthropic.claude-sonnet-5-5", "eu", "us.anthropic.claude-sonnet-5-5"},
		{"anthropic.claude-sonnet-5-5", "us", "anthropic.claude-sonnet-5-5"},
	} {
		if got := BedrockInferenceProfileID(c.model, c.scope); got != c.want {
			t.Errorf("BedrockInferenceProfileID(%q, %q) = %q, want %q", c.model, c.scope, got, c.want)
		}
	}
}

func TestBedrockScope(t *testing.T) {
	for _, c := range []struct {
		explicit, region, want string
		err                    bool
	}{
		{"", "us-west-2", "us", false},
		{"", "eu-central-1", "eu", false},
		{"global", "ap-south-1", "global", false},
		{"", "ap-south-1", "", true},
		{"mars", "us-west-2", "", true},
	} {
		got, err := bedrockScope(c.explicit, c.region)
		if (err != nil) != c.err || got != c.want {
			t.Errorf("bedrockScope(%q, %q) = %q, %v", c.explicit, c.region, got, err)
		}
	}
}

// The tools in a real serialized request must be valid JSON Schema
// objects: type object, a properties map of schema objects, and required
// naming declared properties.
func TestToolInputSchemasAreValidObjects(t *testing.T) {
	api := &fakeMessagesAPI{responses: []string{endTurn}}
	srv := httptest.NewServer(api)
	defer srv.Close()
	runFake(t, firstPartyLLM(t, srv), RunConfig{})
	tools, _ := api.bodies[0]["tools"].([]any)
	if len(tools) == 0 {
		t.Fatal("no tools sent")
	}
	primitive := map[string]bool{"string": true, "integer": true, "number": true, "boolean": true, "array": true, "object": true, "null": true}
	for _, raw := range tools {
		tool := raw.(map[string]any)
		name := tool["name"]
		schema, ok := tool["input_schema"].(map[string]any)
		if !ok || schema["type"] != "object" {
			t.Errorf("%v: input_schema type = %v", name, schema["type"])
			continue
		}
		props, ok := schema["properties"].(map[string]any)
		if !ok {
			t.Errorf("%v: properties is not an object: %v", name, schema["properties"])
			continue
		}
		for pname, pv := range props {
			ps, ok := pv.(map[string]any)
			if !ok {
				t.Errorf("%v.%s: property schema is not an object: %v", name, pname, pv)
				continue
			}
			if ty, ok := ps["type"].(string); ok && !primitive[ty] {
				t.Errorf("%v.%s: type %q is not a JSON Schema type", name, pname, ty)
			}
		}
		if req, ok := schema["required"].([]any); ok {
			for _, r := range req {
				if _, ok := props[r.(string)]; !ok {
					t.Errorf("%v: required %q is not a declared property", name, r)
				}
			}
		}
	}
}

func TestToolResultContent(t *testing.T) {
	cases := []struct {
		outcome gauntlet.StoopOutcome
		prefix  string
		isError bool
	}{
		{gauntlet.StoopOutcome{Decision: gauntlet.Allowed, Result: "ok"}, "ok", false},
		{gauntlet.StoopOutcome{Decision: gauntlet.Allowed, ExecutionError: "exit code 1"}, "[EXECUTION FAILED] exit code 1", true},
		{gauntlet.StoopOutcome{Decision: gauntlet.Thwarted, ThwartReason: "policy"}, "[THWARTED] policy", false},
	}
	for _, c := range cases {
		got, isErr := toolResultContent(c.outcome)
		if !strings.HasPrefix(got, c.prefix) || isErr != c.isError {
			t.Errorf("toolResultContent(%+v) = %q, %v", c.outcome, got, isErr)
		}
	}
}

func TestToolResultIsErrorSerialized(t *testing.T) {
	api := &fakeMessagesAPI{responses: []string{endTurn}}
	srv := httptest.NewServer(api)
	defer srv.Close()
	_, err := firstPartyLLM(t, srv).Complete(context.Background(), LLMRequest{
		Model: "claude-sonnet-5-5",
		Messages: []LLMMessage{
			{Role: "user", Content: []LLMContent{{Type: "text", Text: "go"}}},
			{Role: "assistant", Content: []LLMContent{{Type: "tool_use", ToolUseID: "tu1", ToolName: "read_file", ToolInput: map[string]any{}}}},
			{Role: "user", Content: []LLMContent{{Type: "tool_result", ToolResultID: "tu1", ToolResultContent: "[EXECUTION FAILED] x", IsError: true}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(api.bodies[0]["messages"])
	if !strings.Contains(string(body), `"is_error":true`) {
		t.Errorf("tool_result lacks is_error: %s", body)
	}
}

// A Stoop that errors (here commit_changes without explicit paths) still
// ends the session, so the quill gets its cast summary.
func TestStoopErrorStillWritesCastSummary(t *testing.T) {
	commitNoPaths := `{"id":"msg_c","type":"message","role":"assistant","model":"m",
 "content":[{"type":"tool_use","id":"tc","name":"commit_changes","input":{"repository_path":"/home/scott/src/configs-demo","message":"Migrate configs to YAML"}}],
 "stop_reason":"tool_use","stop_sequence":null,
 "usage":{"input_tokens":50,"output_tokens":10,"cache_creation_input_tokens":0,"cache_read_input_tokens":0}}`
	api := &fakeMessagesAPI{responses: []string{commitNoPaths}}
	srv := httptest.NewServer(api)
	defer srv.Close()
	plan := compilePlan(t, "example1_json_to_yaml.yaml")
	dir := t.TempDir()
	sum, err := RunCast(context.Background(), gauntlet.PlanFromCompiled(plan), firstPartyLLM(t, srv), RunConfig{
		CastID: "stooperr", SpecsDir: filepath.Join(repoRoot(t), "specs", "cli"), QuillDir: dir,
	})
	if err == nil {
		t.Skip("commit_changes without paths no longer errors; nothing to test here")
	}
	if sum.RecallReason != gauntlet.RecallAgentError || sum.Usage.InputTokens != 50 {
		t.Errorf("summary %+v, want agent_error with the turn's usage", sum)
	}
	entries, _ := quill.ReadAll(filepath.Join(dir, "stooperr.jsonl"))
	if len(entries) == 0 || entries[len(entries)-1].CastSummary == nil {
		t.Errorf("no cast summary after a Stoop error")
	}
}

func TestToolResultContent_Rejected(t *testing.T) {
	got, isErr := toolResultContent(gauntlet.StoopOutcome{Decision: gauntlet.Rejected, RejectReason: "list each file"})
	if got != "[REJECTED] list each file" || !isErr {
		t.Errorf("toolResultContent(Rejected) = %q, %v", got, isErr)
	}
}

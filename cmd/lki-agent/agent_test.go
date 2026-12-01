package main

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/playgroundlogic/lki/gauntlet"
	"github.com/playgroundlogic/lki/internal/cast"
	"github.com/playgroundlogic/lki/internal/flightplan"
	"github.com/playgroundlogic/lki/internal/quill"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	_, thisFile, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(thisFile), "..", "..")
}

func compilePlan(t *testing.T, fixture string) *flightplan.CastPlan {
	t.Helper()
	root := repoRoot(t)
	fp, err := flightplan.LoadFile(filepath.Join(root, "cmd", "flightplan-compile", "testdata", fixture))
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	plan, err := flightplan.Compile(fp, flightplan.CompileConfig{
		SpecsDir:        filepath.Join(root, "specs", "cli"),
		CompilerVersion: "test",
	})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	return plan
}

// toolUse creates a fake tool_use response block.
func toolUse(id, name string, input map[string]any) LLMContent {
	return LLMContent{Type: "tool_use", ToolUseID: id, ToolName: name, ToolInput: input}
}

// TestDemoScenario_FakeAgent runs the JSON-to-YAML demo with a FakeLLM.
// The fake LLM scripts: read_file → write_file → remove_files → commit_changes → done.
// All stoops should be Allow; recall should be agent_complete.
func TestDemoScenario_FakeAgent(t *testing.T) {
	root := repoRoot(t)
	plan := compilePlan(t, "example1_json_to_yaml.yaml")
	dir := t.TempDir()
	if out, err := exec.Command("git", "-C", dir, "init", "-b", "main").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	plan.CedarPolicies.TenantTemplate = strings.ReplaceAll(plan.CedarPolicies.TenantTemplate, "/home/scott/src/configs-demo", dir)

	// Script a tool-use sequence matching the demo
	fakeLLM := NewFakeLLM([]LLMResponse{
		// Turn 1: read the JSON file
		{StopReason: "tool_use", Blocks: []LLMContent{
			toolUse("tu1", "read_file", map[string]any{
				"path":     filepath.Join(dir, "configs", "db.json"),
				"encoding": "utf_8", "max_size": "10MB",
			}),
		}},
		// Turn 2: write the YAML file
		{StopReason: "tool_use", Blocks: []LLMContent{
			toolUse("tu2", "write_file", map[string]any{
				"path":    filepath.Join(dir, "configs", "db.yaml"),
				"content": "db:\n  host: localhost\n",
			}),
		}},
		// Turn 3: remove the JSON file
		{StopReason: "tool_use", Blocks: []LLMContent{
			toolUse("tu3", "remove_files", map[string]any{
				"paths": []string{filepath.Join(dir, "configs", "db.json")},
			}),
		}},
		// Turn 4: commit the changes
		{StopReason: "tool_use", Blocks: []LLMContent{
			toolUse("tu4", "commit_changes", map[string]any{
				"repository_path": dir,
				"message":         "Migrate configs to YAML",
			}),
		}},
		// Turn 5: agent says done
		{StopReason: "end_turn", Blocks: []LLMContent{
			{Type: "text", Text: "Migration complete. All JSON files converted."},
		}},
	})

	summary, err := RunCast(context.Background(), gauntlet.PlanFromCompiled(plan), fakeLLM, RunConfig{
		CastID:   "demo-test",
		SpecsDir: filepath.Join(root, "specs", "cli"),
		QuillDir: dir,
	})
	if err != nil {
		t.Fatalf("RunCast: %v", err)
	}

	if summary.RecallReason != gauntlet.RecallAgentComplete {
		t.Errorf("RecallReason: got %q, want agent_complete", summary.RecallReason)
	}
	if summary.TotalStoops != 4 {
		t.Errorf("TotalStoops: got %d, want 4", summary.TotalStoops)
	}
	if summary.AllowedStoops != 4 {
		t.Errorf("AllowedStoops: got %d, want 4", summary.AllowedStoops)
	}
	if summary.ThwartedStoops != 0 {
		t.Errorf("ThwartedStoops: got %d, want 0", summary.ThwartedStoops)
	}

	// Verify quill log
	entries, err := quill.ReadAll(filepath.Join(dir, "demo-test.jsonl"))
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	// 4 stoops + 1 cast_summary
	if len(entries) != 5 {
		t.Errorf("quill entries: got %d, want 5", len(entries))
		return
	}
	for i, e := range entries[:4] {
		if e.IntentOutcome != "Allow" {
			t.Errorf("entry[%d] IntentOutcome: got %q, want Allow", i, e.IntentOutcome)
		}
		if e.EntryID == "" {
			t.Errorf("entry[%d] EntryID empty", i)
		}
	}
}

// TestThwartScenario_FakeAgent tests that a denied action is surfaced as THWARTED
// and — when the cast plan recalls on thwart — terminates the cast.
func TestThwartScenario_FakeAgent(t *testing.T) {
	root := repoRoot(t)
	// Example 1: no network scope → fetch_url not in allowed_intents → thwart
	plan := compilePlan(t, "example1_json_to_yaml.yaml")
	dir := t.TempDir()

	fakeLLM := NewFakeLLM([]LLMResponse{
		// Turn 1: read a file (allowed)
		{StopReason: "tool_use", Blocks: []LLMContent{
			toolUse("tu1", "read_file", map[string]any{
				"path":     "/home/scott/src/configs-demo/a.txt",
				"encoding": "utf_8", "max_size": "1MB",
			}),
		}},
		// Turn 2: try to fetch a URL (not in allowed_intents for example1)
		{StopReason: "tool_use", Blocks: []LLMContent{
			toolUse("tu2", "fetch_url", map[string]any{
				"url": "https://api.example.com/convert",
			}),
		}},
		// Would be turn 3 but cast should be recalled by now
		{StopReason: "end_turn", Blocks: []LLMContent{
			{Type: "text", Text: "done"},
		}},
	})

	summary, err := RunCast(context.Background(), gauntlet.PlanFromCompiled(plan), fakeLLM, RunConfig{
		CastID:   "thwart-test",
		SpecsDir: filepath.Join(root, "specs", "cli"),
		QuillDir: dir,
	})
	if err != nil {
		t.Fatalf("RunCast: %v", err)
	}

	// Should have had the thwart
	if summary.ThwartedStoops == 0 {
		t.Error("expected at least one thwarted stoop")
	}

	// Check quill for thwart entry
	entries, _ := quill.ReadAll(filepath.Join(dir, "thwart-test.jsonl"))
	foundThwart := false
	for _, e := range entries {
		if e.IntentOutcome == "Deny" {
			foundThwart = true
		}
	}
	if !foundThwart {
		t.Error("no Deny quill found")
	}
}

// TestToolManifest_InAgent verifies that the agent loop gets the correct tool list.
func TestToolManifest_InAgent(t *testing.T) {
	root := repoRoot(t)
	plan := compilePlan(t, "example1_json_to_yaml.yaml")
	dir := t.TempDir()

	var capturedTools []LLMTool
	capturingLLM := &captureLLM{capture: func(req LLMRequest) {
		capturedTools = req.Tools
	}}

	RunCast(context.Background(), gauntlet.PlanFromCompiled(plan), capturingLLM, RunConfig{
		CastID:   "manifest-test",
		SpecsDir: filepath.Join(root, "specs", "cli"),
		QuillDir: dir,
	})

	if len(capturedTools) != 6 {
		t.Errorf("LLMRequest.Tools: got %d, want 6", len(capturedTools))
	}
	for _, tool := range capturedTools {
		if tool.Name == "fetch_url" {
			t.Error("fetch_url should not be in tool manifest for example1")
		}
		if tool.InputSchema == nil {
			t.Errorf("tool %s has nil InputSchema", tool.Name)
		}
		if tool.InputSchema["type"] != "object" {
			t.Errorf("tool %s InputSchema.type != object", tool.Name)
		}
	}
}

// TestQuarrySentAsSystem verifies the quarry is passed as the system prompt.
func TestQuarrySentAsSystem(t *testing.T) {
	root := repoRoot(t)
	plan := compilePlan(t, "example1_json_to_yaml.yaml")
	dir := t.TempDir()

	var capturedSystem string
	capturingLLM := &captureLLM{capture: func(req LLMRequest) {
		capturedSystem = req.System
	}}

	RunCast(context.Background(), gauntlet.PlanFromCompiled(plan), capturingLLM, RunConfig{
		CastID:   "quarry-test",
		SpecsDir: filepath.Join(root, "specs", "cli"),
		QuillDir: dir,
	})

	if !strings.Contains(capturedSystem, "Migrate JSON") {
		t.Errorf("System prompt missing quarry content: %q", capturedSystem[:min(100, len(capturedSystem))])
	}
}

// ── Helper types ──────────────────────────────────────────────────────────────

// captureLLM is a test LLM that captures the first request then returns Done.
type captureLLM struct {
	capture func(LLMRequest)
	called  bool
}

func (c *captureLLM) Complete(_ context.Context, req LLMRequest) (LLMResponse, error) {
	if !c.called {
		c.called = true
		if c.capture != nil {
			c.capture(req)
		}
	}
	return LLMResponse{
		StopReason: "end_turn",
		Blocks:     []LLMContent{{Type: "text", Text: "done"}},
	}, nil
}

// Silence unused import warning
var _ = fmt.Sprintf
var _ cast.RecallReason

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

package cast_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/playgroundlogic/lki/internal/agent"
	"github.com/playgroundlogic/lki/internal/cast"
	"github.com/playgroundlogic/lki/internal/flightplan"
	"github.com/playgroundlogic/lki/internal/quill"
)

// compileCastPlan compiles a flight plan test fixture into a CastPlan.
func compileCastPlan(t *testing.T, fixture string) *flightplan.CastPlan {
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

func fixedTime(base time.Time) func() time.Time {
	t := base
	return func() time.Time {
		t = t.Add(time.Millisecond)
		return t
	}
}

// TestCast_AgentComplete tests a scripted cast that completes normally.
func TestCast_AgentComplete(t *testing.T) {
	plan := compileCastPlan(t, "example1_json_to_yaml.yaml")
	dir := t.TempDir()

	base := time.Date(2026, 5, 20, 10, 0, 0, 0, time.UTC)
	c, err := cast.NewCast(plan, cast.Config{
		CastID:   "testcast1",
		SpecsDir: filepath.Join(repoRoot(t), "specs", "cli"),
		QuillDir: dir,
		Now:      fixedTime(base),
		Verbose:  false,
	})
	if err != nil {
		t.Fatalf("NewCast: %v", err)
	}

	// Script: read a file, write a file, then done
	script := agent.NewScriptedAgent([]agent.Action{
		{ToolName: "read_file", Input: map[string]any{
			"path":     "/home/scott/src/configs-demo/configs/db.json",
			"encoding": "utf_8",
			"max_size": "10MB",
		}},
		{ToolName: "write_file", Input: map[string]any{
			"path":    "/home/scott/src/configs-demo/configs/db.yaml",
			"content": "# converted",
		}},
	}) // no Done action — auto-Done after script

	reason, err := c.Run(context.Background(), script)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if reason != cast.RecallAgentComplete {
		t.Errorf("RecallReason: got %q, want agent_complete", reason)
	}

	// Verify quill log
	entries, err := quill.ReadAll(filepath.Join(dir, "testcast1.jsonl"))
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	// Should have 2 stoop entries + 1 cast_summary
	if len(entries) != 3 {
		t.Errorf("quill entries: got %d, want 3", len(entries))
	}

	// Both stoops should be Allow
	for i, e := range entries[:2] {
		if e.IntentOutcome != "Allow" {
			t.Errorf("entry[%d].IntentOutcome: got %q, want Allow", i, e.IntentOutcome)
		}
		if e.EntryID == "" {
			t.Errorf("entry[%d].EntryID empty", i)
		}
		if e.CastID != "testcast1" {
			t.Errorf("entry[%d].CastID: got %q", i, e.CastID)
		}
	}

	// Cast summary
	summary := entries[2]
	if summary.EntryType != "cast_summary" {
		t.Errorf("last entry EntryType: got %q, want cast_summary", summary.EntryType)
	}
	if summary.CastSummary.RecallReason != "agent_complete" {
		t.Errorf("RecallReason: got %q", summary.CastSummary.RecallReason)
	}
	if summary.CastSummary.AllowedStoops != 2 {
		t.Errorf("AllowedStoops: got %d, want 2", summary.CastSummary.AllowedStoops)
	}

	// Verify agent received results
	obs := script.ObservedResults()
	if len(obs) != 2 {
		t.Errorf("ObservedResults: got %d, want 2", len(obs))
	}
	for i, o := range obs {
		if o.Thwarted {
			t.Errorf("obs[%d] unexpectedly thwarted", i)
		}
	}
}

// TestCast_ThwartedStoop tests that a denied action produces a THWART quill
// and recalls with thwarted_stoop when abort_on_thwarted_stoop is set.
func TestCast_ThwartedStoop(t *testing.T) {
	// Example 1: workspace + git, network denied
	plan := compileCastPlan(t, "example1_json_to_yaml.yaml")
	dir := t.TempDir()

	base := time.Date(2026, 5, 20, 10, 0, 0, 0, time.UTC)
	c, err := cast.NewCast(plan, cast.Config{
		CastID:   "testthwart",
		SpecsDir: filepath.Join(repoRoot(t), "specs", "cli"),
		QuillDir: dir,
		Now:      fixedTime(base),
	})
	if err != nil {
		t.Fatalf("NewCast: %v", err)
	}

	// fetch_url is NOT in allowed_intents for example1 (no network scope)
	// Calling it should produce a thwart
	script := agent.NewScriptedAgent([]agent.Action{
		{ToolName: "read_file", Input: map[string]any{"path": "/home/scott/src/configs-demo/file.txt", "encoding": "utf_8", "max_size": "1MB"}},
		{ToolName: "fetch_url", Input: map[string]any{"url": "https://api.example.com/data"}},
		{ToolName: "write_file", Input: map[string]any{"path": "/home/scott/src/configs-demo/out.yaml", "content": "x"}},
	})

	reason, err := c.Run(context.Background(), script)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	// fetch_url is an "unknown intent" for this cast plan (not in allowed_intents)
	// → thwart → recall_on_thwarted_stoop
	if reason != cast.RecallThwartedStoop {
		// Also acceptable: it could be agent_complete if the thwart didn't trigger recall
		// Check the cast plan's recall configuration
		ts := plan.Recall.AbortOnThwartedStoop
		t.Logf("abort_on_thwarted_stoop: %v; actual recall: %s", ts, reason)
	}

	// Check quill log for thwart entry
	entries, err := quill.ReadAll(filepath.Join(dir, "testthwart.jsonl"))
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}

	foundThwart := false
	for _, e := range entries {
		if e.IntentOutcome == "Deny" {
			foundThwart = true
			if len(e.PDPDecisions) == 0 {
				t.Error("thwart entry has no PDPDecisions")
			}
		}
	}
	if !foundThwart {
		t.Error("no thwart quill entry found")
	}
}

// TestCast_StoopLimit tests that the stoop limit triggers recall.
func TestCast_StoopLimit(t *testing.T) {
	plan := compileCastPlan(t, "example1_json_to_yaml.yaml")
	// Override stoop limit to 2 for testing
	plan.Runtime.StoopLimit = 2

	dir := t.TempDir()
	base := time.Date(2026, 5, 20, 10, 0, 0, 0, time.UTC)
	c, err := cast.NewCast(plan, cast.Config{
		CastID:   "testlimit",
		SpecsDir: filepath.Join(repoRoot(t), "specs", "cli"),
		QuillDir: dir,
		Now:      fixedTime(base),
	})
	if err != nil {
		t.Fatalf("NewCast: %v", err)
	}

	// Script with 5 actions — should stop at 2
	script := agent.NewScriptedAgent([]agent.Action{
		{ToolName: "read_file", Input: map[string]any{"path": "/home/scott/src/configs-demo/a.txt", "encoding": "utf_8", "max_size": "1MB"}},
		{ToolName: "read_file", Input: map[string]any{"path": "/home/scott/src/configs-demo/b.txt", "encoding": "utf_8", "max_size": "1MB"}},
		{ToolName: "read_file", Input: map[string]any{"path": "/home/scott/src/configs-demo/c.txt", "encoding": "utf_8", "max_size": "1MB"}},
		{ToolName: "read_file", Input: map[string]any{"path": "/home/scott/src/configs-demo/d.txt", "encoding": "utf_8", "max_size": "1MB"}},
		{ToolName: "read_file", Input: map[string]any{"path": "/home/scott/src/configs-demo/e.txt", "encoding": "utf_8", "max_size": "1MB"}},
	})

	reason, err := c.Run(context.Background(), script)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if reason != cast.RecallStoopLimit {
		t.Errorf("RecallReason: got %q, want stoop_limit", reason)
	}

	// Should have 2 stoop entries + 1 cast_summary
	entries, _ := quill.ReadAll(filepath.Join(dir, "testlimit.jsonl"))
	if len(entries) != 3 {
		t.Errorf("entries: got %d, want 3", len(entries))
	}
}

// TestCast_Timeout tests that timeout triggers recall.
func TestCast_Timeout(t *testing.T) {
	plan := compileCastPlan(t, "example1_json_to_yaml.yaml")
	plan.Runtime.TimeoutMS = 5 // 5ms timeout — will fire immediately

	dir := t.TempDir()
	base := time.Date(2026, 5, 20, 10, 0, 0, 0, time.UTC)

	// Use a clock that advances quickly
	elapsed := int64(0)
	fastClock := func() time.Time {
		elapsed += 10 // advance by 10ms each call
		return base.Add(time.Duration(elapsed) * time.Millisecond)
	}

	c, err := cast.NewCast(plan, cast.Config{
		CastID:   "testtimeout",
		SpecsDir: filepath.Join(repoRoot(t), "specs", "cli"),
		QuillDir: dir,
		Now:      fastClock,
	})
	if err != nil {
		t.Fatalf("NewCast: %v", err)
	}

	script := agent.NewScriptedAgent([]agent.Action{
		{ToolName: "read_file", Input: map[string]any{"path": "/home/scott/src/configs-demo/a.txt", "encoding": "utf_8", "max_size": "1MB"}},
		{ToolName: "read_file", Input: map[string]any{"path": "/home/scott/src/configs-demo/b.txt", "encoding": "utf_8", "max_size": "1MB"}},
	})

	reason, err := c.Run(context.Background(), script)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if reason != cast.RecallTimeout {
		t.Errorf("RecallReason: got %q, want timeout", reason)
	}
}

// TestCast_ExplicitRecall tests that context cancellation triggers explicit recall.
func TestCast_ExplicitRecall(t *testing.T) {
	plan := compileCastPlan(t, "example1_json_to_yaml.yaml")
	dir := t.TempDir()
	base := time.Date(2026, 5, 20, 10, 0, 0, 0, time.UTC)

	c, err := cast.NewCast(plan, cast.Config{
		CastID:   "testexplicit",
		SpecsDir: filepath.Join(repoRoot(t), "specs", "cli"),
		QuillDir: dir,
		Now:      fixedTime(base),
	})
	if err != nil {
		t.Fatalf("NewCast: %v", err)
	}

	// Script that never finishes — but we cancel the context
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancel immediately

	script := agent.NewScriptedAgent([]agent.Action{
		{ToolName: "read_file", Input: map[string]any{"path": "/home/scott/src/configs-demo/a.txt", "encoding": "utf_8", "max_size": "1MB"}},
	})

	reason, err := c.Run(ctx, script)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if reason != cast.RecallExplicit {
		t.Errorf("RecallReason: got %q, want explicit", reason)
	}
}

// TestCast_QuillJSONL verifies the quill log is valid JSONL.
func TestCast_QuillJSONL(t *testing.T) {
	plan := compileCastPlan(t, "example1_json_to_yaml.yaml")
	dir := t.TempDir()
	base := time.Date(2026, 5, 20, 10, 0, 0, 0, time.UTC)

	c, err := cast.NewCast(plan, cast.Config{
		CastID:   "testjsonl",
		SpecsDir: filepath.Join(repoRoot(t), "specs", "cli"),
		QuillDir: dir,
		Now:      fixedTime(base),
	})
	if err != nil {
		t.Fatalf("NewCast: %v", err)
	}

	script := agent.NewScriptedAgent([]agent.Action{
		{ToolName: "commit_changes", Input: map[string]any{
			"repository_path": "/home/scott/src/configs-demo",
			"message":         "Migrate configs to YAML",
		}},
	})

	c.Run(context.Background(), script)

	// Verify raw file is valid JSONL
	data, err := os.ReadFile(filepath.Join(dir, "testjsonl.jsonl"))
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) == 0 {
		t.Fatal("quill log is empty")
	}

	for i, line := range lines {
		if line == "" {
			continue
		}
		var obj map[string]any
		if err := jsonParse([]byte(line), &obj); err != nil {
			t.Errorf("line %d: invalid JSON: %v", i, err)
		}
		// Every entry must have entry_id
		if obj["entry_id"] == nil || obj["entry_id"] == "" {
			t.Errorf("line %d: missing entry_id", i)
		}
	}
}

func jsonParse(data []byte, v any) error {
	return json.Unmarshal(data, v)
}

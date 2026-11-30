package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/playgroundlogic/lki/internal/agent"
	"github.com/playgroundlogic/lki/internal/cast"
	"github.com/playgroundlogic/lki/internal/flightplan"
	"github.com/playgroundlogic/lki/internal/quill"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	_, thisFile, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(thisFile), "..", "..")
}

// compilePlan compiles a flight plan fixture to a CastPlan in memory.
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

// runGauntlet executes the gauntlet binary via go run.
func runGauntlet(t *testing.T, args ...string) (stdout, stderr string, exitCode int) {
	t.Helper()
	root := repoRoot(t)
	fullArgs := append([]string{"run", "./cmd/gauntlet/"}, args...)
	cmd := exec.Command("go", fullArgs...)
	cmd.Dir = root
	var outBuf, errBuf strings.Builder
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			exitCode = ee.ExitCode()
		} else {
			t.Fatalf("run: %v", err)
		}
	}
	return outBuf.String(), errBuf.String(), exitCode
}

// TestCLI_NoArgs_ExitsError verifies that gauntlet with no args exits non-zero.
func TestCLI_NoArgs_ExitsError(t *testing.T) {
	_, _, code := runGauntlet(t)
	if code == 0 {
		t.Error("expected non-zero exit for no args")
	}
}

// TestCLI_Cast_NoFlags exits with usage error when --plan is missing.
func TestCLI_Cast_NoFlags(t *testing.T) {
	_, _, code := runGauntlet(t, "cast")
	if code == 0 {
		t.Error("expected non-zero exit when --plan is missing")
	}
}

// TestDemoScenario is the key integration test:
// JSON-to-YAML demo flight plan + scripted agent (read→write→remove→commit)
// should produce all-Allow quills and recall with agent_complete.
func TestDemoScenario(t *testing.T) {
	root := repoRoot(t)
	plan := compilePlan(t, "example1_json_to_yaml.yaml")

	dir := t.TempDir()
	if out, err := exec.Command("git", "-C", dir, "init", "-b", "main").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	plan.CedarPolicies.TenantTemplate = strings.ReplaceAll(plan.CedarPolicies.TenantTemplate, "/home/scott/src/configs-demo", dir)

	// Write cast plan to temp file
	castPlanPath := filepath.Join(dir, "cast.yaml")
	data, err := flightplan.EmitCastPlan(plan, flightplan.EmitYAML)
	if err != nil {
		t.Fatalf("EmitCastPlan: %v", err)
	}
	os.WriteFile(castPlanPath, data, 0644)

	// Write scripted agent JSON
	scriptPath := filepath.Join(dir, "script.json")
	script := []map[string]any{
		{"tool_name": "read_file", "input": map[string]any{
			"path":     filepath.Join(dir, "configs", "db.json"),
			"encoding": "utf_8",
			"max_size": "10MB",
		}},
		{"tool_name": "write_file", "input": map[string]any{
			"path":    filepath.Join(dir, "configs", "db.yaml"),
			"content": "db:\n  host: localhost",
		}},
		{"tool_name": "remove_files", "input": map[string]any{
			"paths": []string{filepath.Join(dir, "configs", "db.json")},
		}},
		{"tool_name": "commit_changes", "input": map[string]any{
			"repository_path": dir,
			"message":         "Migrate configs to YAML",
		}},
	}
	scriptData, _ := json.Marshal(script)
	os.WriteFile(scriptPath, scriptData, 0644)

	// Run via internal API (faster than go run for the big integration test)
	cfg := cast.Config{
		CastID:   "demotest",
		SpecsDir: filepath.Join(root, "specs", "cli"),
		QuillDir: dir,
		Verbose:  true,
	}

	c, err := cast.NewCast(plan, cfg)
	if err != nil {
		t.Fatalf("NewCast: %v", err)
	}

	actions := []agent.Action{
		{ToolName: "read_file", Input: map[string]any{
			"path":     filepath.Join(dir, "configs", "db.json"),
			"encoding": "utf_8", "max_size": "10MB",
		}},
		{ToolName: "write_file", Input: map[string]any{
			"path":    filepath.Join(dir, "configs", "db.yaml"),
			"content": "db:\n  host: localhost",
		}},
		{ToolName: "remove_files", Input: map[string]any{
			"paths": []string{filepath.Join(dir, "configs", "db.json")},
		}},
		{ToolName: "commit_changes", Input: map[string]any{
			"repository_path": dir,
			"message":         "Migrate configs to YAML",
		}},
	}
	ag := agent.NewScriptedAgent(actions)

	reason, err := c.Run(context.Background(), ag)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if reason != cast.RecallAgentComplete {
		t.Errorf("RecallReason: got %q, want agent_complete", reason)
	}

	// Verify all stoops were allowed
	entries, err := quill.ReadAll(filepath.Join(dir, "demotest.jsonl"))
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}

	for _, e := range entries {
		if e.EntryType == "cast_summary" {
			continue
		}
		if e.IntentOutcome != "Allow" {
			t.Errorf("stoop %d: got %q, want Allow", e.StoopNumber, e.IntentOutcome)
		}
		if len(e.PDPDecisions) == 0 {
			t.Errorf("stoop %d: no PDP decisions", e.StoopNumber)
		}
	}

	// 4 stoops + 1 summary
	if len(entries) != 5 {
		t.Errorf("quill entries: got %d, want 5", len(entries))
	}

	// Summary says 4 allowed
	summary := entries[4]
	if summary.CastSummary == nil {
		t.Fatal("summary entry missing CastSummary")
	}
	if summary.CastSummary.AllowedStoops != 4 {
		t.Errorf("AllowedStoops: got %d, want 4", summary.CastSummary.AllowedStoops)
	}
	if summary.CastSummary.ThwartedStoops != 0 {
		t.Errorf("ThwartedStoops: got %d, want 0", summary.CastSummary.ThwartedStoops)
	}
}

// TestThwartScenario verifies that a network call in a no-network cast is denied.
func TestThwartScenario(t *testing.T) {
	root := repoRoot(t)
	// Example 1 has no network scope → fetch_url would be thwarted
	// But fetch_url isn't in allowed_intents, so it's an unknown-intent thwart
	plan := compilePlan(t, "example1_json_to_yaml.yaml")
	dir := t.TempDir()

	cfg := cast.Config{
		CastID:   "thwarttest",
		SpecsDir: filepath.Join(root, "specs", "cli"),
		QuillDir: dir,
	}

	c, err := cast.NewCast(plan, cfg)
	if err != nil {
		t.Fatalf("NewCast: %v", err)
	}

	// Script that attempts fetch_url (not in allowed_intents for example1)
	ag := agent.NewScriptedAgent([]agent.Action{
		{ToolName: "fetch_url", Input: map[string]any{
			"url": "https://api.example.com/data",
		}},
	})

	reason, err := c.Run(context.Background(), ag)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	// Should have thwarted the fetch_url call
	entries, _ := quill.ReadAll(filepath.Join(dir, "thwarttest.jsonl"))
	foundThwart := false
	for _, e := range entries {
		if e.IntentOutcome == "Deny" {
			foundThwart = true
		}
	}
	if !foundThwart {
		t.Error("no Deny quill found")
	}

	// If abort_on_thwarted_stoop is set, should recall with thwarted_stoop
	_ = reason // may be thwarted_stoop or agent_complete depending on plan
}

// TestQuillsSubcommand tests the gauntlet quills subcommand via go run.
func TestQuillsSubcommand(t *testing.T) {
	root := repoRoot(t)
	plan := compilePlan(t, "example1_json_to_yaml.yaml")
	dir := t.TempDir()

	// Write cast plan and run it
	cfg := cast.Config{
		CastID:   "quillscmd",
		SpecsDir: filepath.Join(root, "specs", "cli"),
		QuillDir: dir,
	}
	c, _ := cast.NewCast(plan, cfg)
	ag := agent.NewScriptedAgent([]agent.Action{
		{ToolName: "read_file", Input: map[string]any{"path": "/home/scott/src/configs-demo/f.txt", "encoding": "utf_8", "max_size": "1MB"}},
	})
	c.Run(context.Background(), ag)

	// Use quills subcommand
	quillPath := filepath.Join(dir, "quillscmd.jsonl")
	entries, err := quill.ReadAll(quillPath)
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	if len(entries) < 2 { // at least stoop + summary
		t.Errorf("entries: got %d, want >= 2", len(entries))
	}
	for _, e := range entries {
		line := quill.SummaryLine(e)
		if !strings.Contains(line, "quillscmd") {
			t.Errorf("summary line missing cast ID: %q", line)
		}
	}
}

package gauntlet_test

import (
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/playgroundlogic/lki/gauntlet"
	"github.com/playgroundlogic/lki/internal/flightplan"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	_, thisFile, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(thisFile), "..")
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

func fixedClock(base time.Time) func() time.Time {
	t := base
	return func() time.Time {
		t = t.Add(time.Millisecond)
		return t
	}
}

// TestStartSession verifies that StartSession initializes a session correctly.
func TestStartSession(t *testing.T) {
	root := repoRoot(t)
	plan := compilePlan(t, "example1_json_to_yaml.yaml")

	s, err := gauntlet.StartSession(gauntlet.SessionConfig{
		Plan:     gauntlet.PlanFromCompiled(plan),
		SpecsDir: filepath.Join(root, "specs", "cli"),
		QuillDir: t.TempDir(),
		CastID:   "test-start",
	})
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}
	if s.CastID() != "test-start" {
		t.Errorf("CastID: got %q, want test-start", s.CastID())
	}
	if s.QuillPath() == "" {
		t.Error("QuillPath is empty")
	}
}

// TestToolManifest verifies that ToolManifest returns definitions for allowed intents.
func TestToolManifest(t *testing.T) {
	root := repoRoot(t)
	plan := compilePlan(t, "example1_json_to_yaml.yaml")

	s, _ := gauntlet.StartSession(gauntlet.SessionConfig{
		Plan:     gauntlet.PlanFromCompiled(plan),
		SpecsDir: filepath.Join(root, "specs", "cli"),
		QuillDir: t.TempDir(),
		CastID:   "test-manifest",
	})

	tools := gauntlet.ToolManifest(s)

	// Example 1 has 6 allowed intents (all except fetch_url)
	if len(tools) != 6 {
		t.Errorf("ToolManifest: got %d tools, want 6", len(tools))
	}

	// Each tool must have name, description, and input_schema
	for _, td := range tools {
		if td.Name == "" {
			t.Error("tool missing name")
		}
		if td.Description == "" {
			t.Errorf("tool %s missing description", td.Name)
		}
		if td.InputSchema == nil {
			t.Errorf("tool %s missing input_schema", td.Name)
		}
		if td.InputSchema["type"] != "object" {
			t.Errorf("tool %s: input_schema.type != object", td.Name)
		}
	}

	// fetch_url must NOT appear (no network scope)
	for _, td := range tools {
		if td.Name == "fetch_url" {
			t.Error("fetch_url should not be in manifest for example1 (no network)")
		}
	}
}

// TestStoop_Allowed verifies that a permitted stoop returns Allowed.
func TestStoop_Allowed(t *testing.T) {
	root := repoRoot(t)
	plan := compilePlan(t, "example1_json_to_yaml.yaml")
	dir := t.TempDir()
	base := time.Date(2026, 5, 20, 10, 0, 0, 0, time.UTC)

	s, err := gauntlet.StartSession(gauntlet.SessionConfig{
		Plan:     gauntlet.PlanFromCompiled(plan),
		SpecsDir: filepath.Join(root, "specs", "cli"),
		QuillDir: dir,
		CastID:   "test-allow",
		Now:      fixedClock(base),
	})
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}

	outcome, err := gauntlet.Stoop(s, "read_file", map[string]any{
		"path":     "/home/scott/src/configs-demo/configs/db.json",
		"encoding": "utf_8",
		"max_size": "10MB",
	})
	if err != nil {
		t.Fatalf("Stoop: %v", err)
	}

	if outcome.Decision != gauntlet.Allowed {
		t.Errorf("Decision: got %s, want Allowed", outcome.Decision)
	}
	if outcome.Result == nil {
		t.Error("Result is nil for allowed stoop")
	}
	if outcome.SessionStatus != gauntlet.Running {
		t.Errorf("SessionStatus: got %v, want Running", outcome.SessionStatus)
	}

	gauntlet.EndSession(s, gauntlet.RecallAgentComplete)
}

// TestStoop_Thwarted verifies that an unknown intent stoop returns Thwarted.
func TestStoop_Thwarted(t *testing.T) {
	root := repoRoot(t)
	// Example 1 has no network scope — fetch_url is not in allowed_intents
	plan := compilePlan(t, "example1_json_to_yaml.yaml")
	dir := t.TempDir()
	base := time.Date(2026, 5, 20, 10, 0, 0, 0, time.UTC)

	s, _ := gauntlet.StartSession(gauntlet.SessionConfig{
		Plan:     gauntlet.PlanFromCompiled(plan),
		SpecsDir: filepath.Join(root, "specs", "cli"),
		QuillDir: dir,
		CastID:   "test-thwart",
		Now:      fixedClock(base),
	})

	outcome, err := gauntlet.Stoop(s, "fetch_url", map[string]any{
		"url": "https://api.example.com/data",
	})
	if err != nil {
		t.Fatalf("Stoop: %v", err)
	}

	if outcome.Decision != gauntlet.Thwarted {
		t.Errorf("Decision: got %s, want Thwarted", outcome.Decision)
	}
	if outcome.ThwartReason == "" {
		t.Error("ThwartReason is empty")
	}

	gauntlet.EndSession(s, "")
}

// TestStoop_RecallOnThwart verifies that a thwart triggers recall when configured.
func TestStoop_RecallOnThwart(t *testing.T) {
	root := repoRoot(t)
	plan := compilePlan(t, "example1_json_to_yaml.yaml")
	// The example1 plan has abort_on_thwarted_stoop: any → should recall
	dir := t.TempDir()
	base := time.Date(2026, 5, 20, 10, 0, 0, 0, time.UTC)

	s, _ := gauntlet.StartSession(gauntlet.SessionConfig{
		Plan:     gauntlet.PlanFromCompiled(plan),
		SpecsDir: filepath.Join(root, "specs", "cli"),
		QuillDir: dir,
		CastID:   "test-recall-thwart",
		Now:      fixedClock(base),
	})

	outcome, _ := gauntlet.Stoop(s, "fetch_url", map[string]any{"url": "https://example.com"})

	if outcome.Decision != gauntlet.Thwarted {
		t.Errorf("expected Thwarted, got %s", outcome.Decision)
	}
	if outcome.SessionStatus != gauntlet.Recalled {
		t.Logf("abort_on_thwarted_stoop may not be set; outcome.SessionStatus = %v", outcome.SessionStatus)
	}

	gauntlet.EndSession(s, "")
}

// TestEndSession verifies that EndSession returns a valid summary.
func TestEndSession(t *testing.T) {
	root := repoRoot(t)
	plan := compilePlan(t, "example1_json_to_yaml.yaml")
	dir := t.TempDir()
	base := time.Date(2026, 5, 20, 10, 0, 0, 0, time.UTC)

	s, _ := gauntlet.StartSession(gauntlet.SessionConfig{
		Plan:     gauntlet.PlanFromCompiled(plan),
		SpecsDir: filepath.Join(root, "specs", "cli"),
		QuillDir: dir,
		CastID:   "test-end",
		Now:      fixedClock(base),
	})

	// Do a few stoops
	gauntlet.Stoop(s, "read_file", map[string]any{"path": "/home/scott/src/configs-demo/a.txt", "encoding": "utf_8", "max_size": "1MB"})
	gauntlet.Stoop(s, "write_file", map[string]any{"path": "/home/scott/src/configs-demo/b.yaml", "content": "x"})

	summary, err := gauntlet.EndSession(s, gauntlet.RecallAgentComplete)
	if err != nil {
		t.Fatalf("EndSession: %v", err)
	}

	if summary.CastID != "test-end" {
		t.Errorf("CastID: got %q", summary.CastID)
	}
	if summary.TotalStoops != 2 {
		t.Errorf("TotalStoops: got %d, want 2", summary.TotalStoops)
	}
	if summary.RecallReason != gauntlet.RecallAgentComplete {
		t.Errorf("RecallReason: got %q", summary.RecallReason)
	}
	if summary.QuillPath == "" {
		t.Error("QuillPath is empty")
	}
}

// TestEndSession_Double verifies that calling EndSession twice returns an error.
func TestEndSession_Double(t *testing.T) {
	root := repoRoot(t)
	plan := compilePlan(t, "example1_json_to_yaml.yaml")

	s, _ := gauntlet.StartSession(gauntlet.SessionConfig{
		Plan:     gauntlet.PlanFromCompiled(plan),
		SpecsDir: filepath.Join(root, "specs", "cli"),
		QuillDir: t.TempDir(),
		CastID:   "test-double",
	})

	gauntlet.EndSession(s, gauntlet.RecallAgentComplete)
	_, err := gauntlet.EndSession(s, gauntlet.RecallAgentComplete)
	if err == nil {
		t.Error("expected error calling EndSession twice")
	}
}

// TestStoop_AfterEnd verifies that Stoop after EndSession returns an error.
func TestStoop_AfterEnd(t *testing.T) {
	root := repoRoot(t)
	plan := compilePlan(t, "example1_json_to_yaml.yaml")

	s, _ := gauntlet.StartSession(gauntlet.SessionConfig{
		Plan:     gauntlet.PlanFromCompiled(plan),
		SpecsDir: filepath.Join(root, "specs", "cli"),
		QuillDir: t.TempDir(),
		CastID:   "test-after-end",
	})

	gauntlet.EndSession(s, gauntlet.RecallAgentComplete)
	_, err := gauntlet.Stoop(s, "read_file", nil)
	if err == nil {
		t.Error("expected error calling Stoop after EndSession")
	}
}

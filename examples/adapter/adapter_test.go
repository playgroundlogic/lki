package adapter_test

import (
	"path/filepath"
	"testing"

	"github.com/playgroundlogic/lki/gauntlet"
)

var specsDir = filepath.Join("..", "..", "specs", "cli")

// recorder is an Executor implemented outside the lki module.
type recorder struct{ intents []string }

func (r *recorder) Execute(intent string, params map[string]any) gauntlet.ExecResult {
	r.intents = append(r.intents, intent)
	return gauntlet.ExecResult{Output: map[string]any{"ok": true}, DurationMS: 1}
}

func TestSessionThroughPublicAPI(t *testing.T) {
	plan, err := gauntlet.LoadPlan(filepath.Join("testdata", "castplan.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if plan.Bird() == "" || plan.Quarry() == "" {
		t.Fatalf("plan accessors empty: bird=%q quarry=%q", plan.Bird(), plan.Quarry())
	}
	if limit, resource := plan.Budget(); limit <= 0 || resource == "" {
		t.Errorf("budget = %d %q", limit, resource)
	}

	exec := &recorder{}
	s, err := gauntlet.StartSession(gauntlet.SessionConfig{
		Plan: plan, SpecsDir: specsDir, QuillDir: t.TempDir(), CastID: "adapter", Executor: exec,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(gauntlet.ToolManifest(s)) == 0 {
		t.Fatal("empty tool manifest")
	}

	read, err := gauntlet.Stoop(s, "read_file", map[string]any{"path": "/home/scott/src/configs-demo/configs/db.json"})
	if err != nil || read.Decision != gauntlet.Allowed {
		t.Fatalf("read inside the workspace: %+v %v", read, err)
	}
	if len(exec.intents) != 1 || exec.intents[0] != "read_file" {
		t.Errorf("external executor calls = %v", exec.intents)
	}

	if _, err := gauntlet.ReportUsage(s, gauntlet.Usage{InputTokens: 100, OutputTokens: 10, CostCents: 0.1}); err != nil {
		t.Fatal(err)
	}

	fetch, err := gauntlet.Stoop(s, "fetch_url", map[string]any{"url": "https://api.example.com/v1"})
	if err != nil || fetch.Decision != gauntlet.Thwarted || fetch.SessionStatus != gauntlet.Recalled {
		t.Fatalf("fetch with network denied: %+v %v", fetch, err)
	}
	if len(exec.intents) != 1 {
		t.Errorf("a thwarted stoop reached the executor: %v", exec.intents)
	}

	sum, err := gauntlet.EndSession(s, fetch.RecallReason)
	if err != nil {
		t.Fatal(err)
	}
	if sum.TotalStoops != 2 || sum.RecallReason != gauntlet.RecallThwartedStoop || sum.Usage.InputTokens != 100 {
		t.Errorf("summary = %+v", sum)
	}
}

func TestStubExecutorThroughPublicAPI(t *testing.T) {
	plan, err := gauntlet.LoadPlan(filepath.Join("testdata", "castplan.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := gauntlet.StartSession(gauntlet.SessionConfig{
		Plan: plan, SpecsDir: specsDir, QuillDir: t.TempDir(), Executor: gauntlet.NewStubExecutor(),
	})
	if err != nil {
		t.Fatal(err)
	}
	out, err := gauntlet.Stoop(s, "read_file", map[string]any{"path": "/home/scott/src/configs-demo/configs/db.json"})
	if err != nil || out.Decision != gauntlet.Allowed || out.Result == nil {
		t.Fatalf("stub read: %+v %v", out, err)
	}
	if _, err := gauntlet.EndSession(s, gauntlet.RecallAgentComplete); err != nil {
		t.Fatal(err)
	}
}

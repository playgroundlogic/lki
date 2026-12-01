package gauntlet_test

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/playgroundlogic/lki/gauntlet"
)

type failingExecutor struct{}

func (failingExecutor) Execute(string, map[string]any) gauntlet.ExecResult {
	return gauntlet.ExecResult{Error: errors.New("command failed: exit code 1")}
}

// An allowed stoop whose intent fails to execute reports the failure.
func TestStoop_ReportsExecutionError(t *testing.T) {
	plan := compilePlan(t, "example1_json_to_yaml.yaml")
	s, err := gauntlet.StartSession(gauntlet.SessionConfig{
		Plan: gauntlet.PlanFromCompiled(plan), SpecsDir: filepath.Join(repoRoot(t), "specs", "cli"), QuillDir: t.TempDir(),
		CastID: "execerr", Executor: failingExecutor{},
	})
	if err != nil {
		t.Fatal(err)
	}
	out, err := gauntlet.Stoop(s, "read_file", map[string]any{"path": "/home/scott/src/configs-demo/configs/db.json"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Decision != gauntlet.Allowed || out.ExecutionError == "" {
		t.Errorf("outcome %+v, want Allowed with an ExecutionError", out)
	}
}

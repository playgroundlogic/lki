package cast_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/playgroundlogic/lki/internal/cast"
	"github.com/playgroundlogic/lki/internal/flightplan"
)

// Tests for #112: a request refused for its inputs is a correctable
// rejection, not a Go error and not a thwart.

func gitWorkspace(t *testing.T) string {
	t.Helper()
	ws, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(ws, "configs"), 0o755)
	os.WriteFile(filepath.Join(ws, "configs", "a.yaml"), []byte("a: 1\n"), 0o644)
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"-c", "user.email=t@lki.test", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "init"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", ws}, args...)...).CombinedOutput(); err != nil {
			t.Skipf("git unavailable: %v %s", err, out)
		}
	}
	return ws
}

func TestStoop_CommitDirectoryPathIsRejectedNotThwarted(t *testing.T) {
	ws := gitWorkspace(t)
	plan, err := flightplan.Compile(&flightplan.FlightPlan{
		FlightPlanVersion: "0.1", RequiresLKIVersion: "0.2",
		Quarry: "Migrate configs.", Bird: "claude-sonnet-5-5", Falconer: "t@lki.test",
		Scope:  flightplan.Scope{Workspace: ws, Git: &flightplan.GitScope{Repo: ws, Branch: "main"}},
		Budget: flightplan.Budget{Duration: "10m", Tokens: "1.00", Stoops: 50},
		Recall: flightplan.Recall{AbortOn: flightplan.AbortOn{ThwartedStoop: flightplan.ThwartedStoopSpec{Value: "any"}}},
	}, flightplan.CompileConfig{SpecsDir: filepath.Join(repoRoot(t), "specs", "cli"), CompilerVersion: "test"})
	if err != nil {
		t.Fatal(err)
	}
	c, err := cast.NewCast(plan, cast.Config{
		CastID: "reject", SpecsDir: filepath.Join(repoRoot(t), "specs", "cli"),
		QuillDir: t.TempDir(), Now: func() time.Time { return time.Unix(0, 0) },
	})
	if err != nil {
		t.Fatal(err)
	}
	res, recall, err := c.ExecuteStoop("commit_changes", map[string]any{
		"repository_path": ws, "message": "Migrate configs to YAML", "paths": []string{"configs"},
	})
	if err != nil {
		t.Fatalf("ExecuteStoop returned an error instead of a rejection: %v", err)
	}
	if !res.Rejected || res.RejectReason == "" || res.Allowed {
		t.Errorf("result %+v, want Rejected with a reason", res)
	}
	if recall != "" || c.ThwartedStoops() != 0 {
		t.Errorf("rejection counted as a thwart: recall=%q thwarted=%d", recall, c.ThwartedStoops())
	}
	e := res.QuillEntry
	if e == nil || e.IntentOutcome != "Error" || e.Execution == nil || e.Execution.Error == nil ||
		e.Execution.Error.Type != "constraint_violation" {
		t.Errorf("quill entry %+v, want intent_outcome Error with constraint_violation", e)
	}

	res, recall, err = c.ExecuteStoop("remove_files", map[string]any{
		"paths": []any{"configs/a.yaml", "configs/../report.yaml"},
	})
	if err != nil || recall != "" || !res.Rejected || !strings.Contains(res.RejectReason, ".. components") {
		t.Fatalf("raw traversal should be rejected before canonicalization: result=%+v recall=%q error=%v", res, recall, err)
	}
}

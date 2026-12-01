package gauntlet_test

import (
	"path/filepath"
	"testing"

	"github.com/playgroundlogic/lki/gauntlet"
	"github.com/playgroundlogic/lki/internal/cast"
)

// #65: a falconer's `gauntlet recall` stops a Surface A session before
// its next stoop; InterruptReason follows abort_on.explicit.
func TestStoop_FalconerRecall(t *testing.T) {
	plan := compilePlan(t, "example1_json_to_yaml.yaml")
	dir := t.TempDir()
	s, err := gauntlet.StartSession(gauntlet.SessionConfig{
		Plan: gauntlet.PlanFromCompiled(plan), SpecsDir: filepath.Join(repoRoot(t), "specs", "cli"), QuillDir: dir, CastID: "recall",
	})
	if err != nil {
		t.Fatal(err)
	}
	params := map[string]any{"path": "/home/scott/src/configs-demo/configs/db.json", "encoding": "utf_8", "max_size": "10MB"}
	if out, err := gauntlet.Stoop(s, "read_file", params); err != nil || out.Decision != gauntlet.Allowed {
		t.Fatalf("first stoop: %+v %v", out, err)
	}
	if err := cast.RequestRecall(dir, "recall"); err != nil {
		t.Fatal(err)
	}
	out, err := gauntlet.Stoop(s, "read_file", params)
	if err != nil {
		t.Fatal(err)
	}
	if out.Decision != gauntlet.Thwarted || out.SessionStatus != gauntlet.Recalled || out.RecallReason != gauntlet.RecallExplicit {
		t.Errorf("stoop after recall: %+v", out)
	}
	sum, err := gauntlet.EndSession(s, out.RecallReason)
	if err != nil || sum.RecallReason != gauntlet.RecallExplicit || sum.TotalStoops != 1 {
		t.Errorf("summary %+v, %v", sum, err)
	}
	if got := s.InterruptReason(); got != gauntlet.RecallExplicit {
		t.Errorf("InterruptReason = %q, want explicit", got)
	}

	plan.Recall.AbortOnExplicitRecall = false
	s2, err := gauntlet.StartSession(gauntlet.SessionConfig{
		Plan: gauntlet.PlanFromCompiled(plan), SpecsDir: filepath.Join(repoRoot(t), "specs", "cli"), QuillDir: dir, CastID: "recall2",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := s2.InterruptReason(); got != gauntlet.RecallInterrupted {
		t.Errorf("InterruptReason with explicit:false = %q, want interrupted", got)
	}
	gauntlet.EndSession(s2, s2.InterruptReason())
}

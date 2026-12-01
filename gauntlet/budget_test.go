package gauntlet_test

import (
	"path/filepath"
	"testing"

	"github.com/playgroundlogic/lki/gauntlet"
)

// #42: once the budget is exhausted, Surface A recalls and thwarts stoops.
func TestReportUsage_ExhaustedBudgetThwartsStoops(t *testing.T) {
	plan := compilePlan(t, "example1_json_to_yaml.yaml")
	plan.Runtime.CostLimitUnits = 100
	plan.Runtime.CostLimitResource = "tokens"
	plan.Recall.AbortOnBudgetExhausted = true
	s, err := gauntlet.StartSession(gauntlet.SessionConfig{
		Plan: gauntlet.PlanFromCompiled(plan), SpecsDir: filepath.Join(repoRoot(t), "specs", "cli"), QuillDir: t.TempDir(), CastID: "budget",
	})
	if err != nil {
		t.Fatal(err)
	}
	r, err := gauntlet.ReportUsage(s, gauntlet.Usage{InputTokens: 80, OutputTokens: 30})
	if err != nil || r != gauntlet.RecallBudgetExhausted {
		t.Fatalf("ReportUsage: recall=%q err=%v, want budget_exhausted", r, err)
	}
	out, err := gauntlet.Stoop(s, "read_file", map[string]any{"path": "/home/scott/src/configs-demo/configs/db.json"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Decision != gauntlet.Thwarted || out.RecallReason != gauntlet.RecallBudgetExhausted {
		t.Errorf("stoop after exhaustion: %+v", out)
	}
	sum, err := gauntlet.EndSession(s, r)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Usage.InputTokens != 80 || sum.Usage.OutputTokens != 30 {
		t.Errorf("summary usage = %+v", sum.Usage)
	}
	if sum.TotalStoops != 0 {
		t.Errorf("a stoop ran after the budget was exhausted: %d", sum.TotalStoops)
	}
}

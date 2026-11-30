package cast_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/playgroundlogic/lki/internal/cast"
)

// Tests for #42: reported usage is enforced against the cast budget.

func budgetCast(t *testing.T, limit int64, resource string, abort bool) *cast.Cast {
	t.Helper()
	plan := compileCastPlan(t, "example1_json_to_yaml.yaml")
	plan.Runtime.CostLimitUnits = limit
	plan.Runtime.CostLimitResource = resource
	plan.Recall.AbortOnBudgetExhausted = abort
	c, err := cast.NewCast(plan, cast.Config{
		CastID: "budget", SpecsDir: filepath.Join(repoRoot(t), "specs", "cli"),
		QuillDir: t.TempDir(), Now: func() time.Time { return time.Unix(0, 0) },
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestReportUsage_TokenBudgetRecalls(t *testing.T) {
	c := budgetCast(t, 1000, "tokens", true)
	if r, err := c.ReportUsage(cast.Usage{InputTokens: 500, OutputTokens: 100}); err != nil || r != "" {
		t.Fatalf("under budget: recall=%q err=%v", r, err)
	}
	r, err := c.ReportUsage(cast.Usage{InputTokens: 300, OutputTokens: 100})
	if err != nil || r != cast.RecallBudgetExhausted {
		t.Fatalf("at budget: recall=%q err=%v, want budget_exhausted", r, err)
	}
	if c.CheckBudgetRecall() != cast.RecallBudgetExhausted {
		t.Error("exhaustion did not persist")
	}
	if got := c.Usage().Tokens(); got != 1000 {
		t.Errorf("accumulated tokens = %d, want 1000", got)
	}
}

func TestReportUsage_NoAbortRecordsButContinues(t *testing.T) {
	c := budgetCast(t, 10, "tokens", false)
	if r, err := c.ReportUsage(cast.Usage{InputTokens: 50}); err != nil || r != "" {
		t.Fatalf("abort_on.budget_exhausted=false: recall=%q err=%v", r, err)
	}
}

func TestReportUsage_CentsBudgetNeedsCost(t *testing.T) {
	c := budgetCast(t, 50, "cents", true)
	if _, err := c.ReportUsage(cast.Usage{InputTokens: 10}); err == nil {
		t.Fatal("expected an error for unpriced usage against a cents budget")
	}
	if r, _ := c.ReportUsage(cast.Usage{InputTokens: 10, CostCents: 30}); r != "" {
		t.Fatalf("30 of 50 cents: recall=%q", r)
	}
	if r, _ := c.ReportUsage(cast.Usage{InputTokens: 10, CostCents: 25}); r != cast.RecallBudgetExhausted {
		t.Fatalf("55 of 50 cents: recall=%q, want budget_exhausted", r)
	}
}

func TestReportUsage_UnlimitedAndNegative(t *testing.T) {
	c := budgetCast(t, -1, "tokens", true)
	if r, err := c.ReportUsage(cast.Usage{InputTokens: 1 << 40}); err != nil || r != "" {
		t.Fatalf("unlimited budget: recall=%q err=%v", r, err)
	}
	if _, err := c.ReportUsage(cast.Usage{InputTokens: -1}); err == nil {
		t.Error("negative usage accepted")
	}
}

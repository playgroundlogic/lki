package main

import (
	"context"
	"math"
	"path/filepath"
	"testing"

	"github.com/playgroundlogic/lki/gauntlet"
	"github.com/playgroundlogic/lki/internal/quill"
)

// Tests for #42: lki-agent reports usage per turn and stops at the budget.

func TestPrice_CostCents(t *testing.T) {
	p, err := priceFor("claude-sonnet-4-6", Price{})
	if err != nil {
		t.Fatal(err)
	}
	// $3/MTok in, $15/MTok out: 1M + 1M tokens = $18.
	if got := p.CostCents(LLMUsage{InputTokens: 1_000_000, OutputTokens: 1_000_000}); math.Abs(got-1800) > 1e-9 {
		t.Errorf("sonnet-4-6 cost = %v cents, want 1800", got)
	}
	h, _ := priceFor("claude-haiku-5-5", Price{})
	short := h.CostCents(LLMUsage{InputTokens: 100_000})
	long := h.CostCents(LLMUsage{InputTokens: 100_001})
	if math.Abs(short-1.0) > 1e-9 || long <= short*4 {
		t.Errorf("haiku-5-5 long-prompt tier not applied: short=%v long=%v", short, long)
	}
	if _, err := priceFor("claude-unknown", Price{}); err == nil {
		t.Error("unknown model priced without an override")
	}
	if o, err := priceFor("claude-unknown", Price{InputPerMTok: 1, OutputPerMTok: 2}); err != nil || o.InputPerMTok != 1 {
		t.Errorf("override not used: %+v %v", o, err)
	}
}

func TestRunCast_RecallsWhenBudgetExhausted(t *testing.T) {
	root := repoRoot(t)
	plan := compilePlan(t, "example1_json_to_yaml.yaml") // tokens: 50¢, bird claude-sonnet-5-5 ($2/MTok in)
	if plan.Runtime.CostLimitResource != "cents" || plan.Runtime.CostLimitUnits != 50 {
		t.Fatalf("fixture budget changed: %d %s", plan.Runtime.CostLimitUnits, plan.Runtime.CostLimitResource)
	}
	dir := t.TempDir()
	read := func(id string) LLMResponse {
		return LLMResponse{StopReason: "tool_use", Usage: LLMUsage{InputTokens: 100_000}, // 20¢ at $2/MTok
			Blocks: []LLMContent{toolUse(id, "read_file", map[string]any{
				"path": "/home/scott/src/configs-demo/configs/db.json", "encoding": "utf_8", "max_size": "10MB",
			})}}
	}
	fake := NewFakeLLM([]LLMResponse{read("t1"), read("t2"), read("t3"), read("t4")})
	sum, err := RunCast(context.Background(), gauntlet.PlanFromCompiled(plan), fake, RunConfig{
		CastID: "budget", SpecsDir: filepath.Join(root, "specs", "cli"), QuillDir: dir,
	})
	if err != nil {
		t.Fatalf("RunCast: %v", err)
	}
	if sum.RecallReason != gauntlet.RecallBudgetExhausted {
		t.Errorf("recall = %q, want budget_exhausted", sum.RecallReason)
	}
	// Turns 1 and 2 (20¢ each) run their stoops; turn 3 reaches 60¢ and
	// recalls before its stoop.
	if sum.TotalStoops != 2 || len(fake.Models) != 3 {
		t.Errorf("stoops=%d model calls=%d, want 2 and 3", sum.TotalStoops, len(fake.Models))
	}
	entries, err := quill.ReadAll(filepath.Join(dir, "budget.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	last := entries[len(entries)-1]
	if last.CastSummary == nil || last.CastSummary.Usage == nil {
		t.Fatalf("cast summary has no usage record: %+v", last.CastSummary)
	}
	u := last.CastSummary.Usage
	if u.InputTokens != 300_000 || math.Abs(u.CostCents-60) > 1e-9 || u.BudgetLimit != 50 ||
		u.BudgetResource != "cents" || !u.BudgetExhausted {
		t.Errorf("usage record = %+v", u)
	}
}

func TestRunCast_UnpricedModelWithCurrencyBudgetFailsEarly(t *testing.T) {
	plan := compilePlan(t, "example1_json_to_yaml.yaml")
	fake := NewFakeLLM(nil)
	_, err := RunCast(context.Background(), gauntlet.PlanFromCompiled(plan), fake, RunConfig{
		Model: "claude-unpriced", SpecsDir: filepath.Join(repoRoot(t), "specs", "cli"), QuillDir: t.TempDir(),
	})
	if err == nil {
		t.Fatal("expected an error before the cast starts")
	}
	if len(fake.Models) != 0 {
		t.Errorf("the model was called %d times before failing", len(fake.Models))
	}
}

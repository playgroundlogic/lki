package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/playgroundlogic/lki/gauntlet"
	"github.com/playgroundlogic/lki/internal/quill"
)

// cancellingLLM cancels the cast's context during the model call and
// returns the context error, as the HTTP client does on Ctrl-C.
type cancellingLLM struct{ cancel context.CancelFunc }

func (c cancellingLLM) Complete(ctx context.Context, _ LLMRequest) (LLMResponse, error) {
	c.cancel()
	return LLMResponse{}, ctx.Err()
}

// #65: an interrupt during a model call ends the cast with reason
// explicit and a cast_summary quill, not an agent_error.
func TestRunCast_InterruptEndsCastExplicitly(t *testing.T) {
	plan := compilePlan(t, "example1_json_to_yaml.yaml")
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sum, err := RunCast(ctx, gauntlet.PlanFromCompiled(plan), cancellingLLM{cancel}, RunConfig{
		CastID: "interrupt", Model: "claude-sonnet-5-5", SpecsDir: filepath.Join(repoRoot(t), "specs", "cli"), QuillDir: dir,
	})
	if err != nil {
		t.Fatalf("RunCast: %v", err)
	}
	if sum.RecallReason != gauntlet.RecallExplicit {
		t.Errorf("recall = %q, want explicit", sum.RecallReason)
	}
	entries, err := quill.ReadAll(filepath.Join(dir, "interrupt.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	last := entries[len(entries)-1]
	if last.CastSummary == nil || last.CastSummary.RecallReason != "explicit" {
		t.Errorf("last quill entry: %+v", last)
	}
}

// #56: lki-agent runs casts, not guard sessions.
func TestRunCast_RefusesGuardPlan(t *testing.T) {
	plan := compilePlan(t, "example1_json_to_yaml.yaml")
	plan.Mode = "guard"
	_, err := RunCast(context.Background(), gauntlet.PlanFromCompiled(plan), NewFakeLLM(nil), RunConfig{
		SpecsDir: filepath.Join(repoRoot(t), "specs", "cli"), QuillDir: t.TempDir(),
	})
	if err == nil || !strings.Contains(err.Error(), "guard plan") {
		t.Errorf("RunCast on a guard plan: %v", err)
	}
}

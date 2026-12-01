package cast_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/playgroundlogic/lki/internal/agent"
	"github.com/playgroundlogic/lki/internal/cast"
	"github.com/playgroundlogic/lki/internal/flightplan"
	"github.com/playgroundlogic/lki/internal/quill"
)

// Tests for #65: falconer recall.

// hookAgent runs a script and calls onObserve after each observed stoop.
type hookAgent struct {
	*agent.ScriptedAgent
	onObserve func()
}

func (h *hookAgent) Observe(r agent.ActionResult) error {
	err := h.ScriptedAgent.Observe(r)
	if h.onObserve != nil {
		h.onObserve()
	}
	return err
}

// failingAgent cancels the cast's context from inside NextAction and
// returns the context's error, as an LLM call does when interrupted.
type failingAgent struct {
	*agent.ScriptedAgent
	cancel context.CancelFunc
}

func (f *failingAgent) NextAction(ctx context.Context) (agent.Action, error) {
	f.cancel()
	return agent.Action{}, ctx.Err()
}

func readStep() agent.Action {
	return agent.Action{ToolName: "read_file", Input: map[string]any{
		"path": "/home/scott/src/configs-demo/a.txt", "encoding": "utf_8", "max_size": "1MB",
	}}
}

func recallCast(t *testing.T, id string, explicit bool) (*cast.Cast, *flightplan.CastPlan, string) {
	t.Helper()
	plan := compileCastPlan(t, "example1_json_to_yaml.yaml")
	plan.Recall.AbortOnExplicitRecall = explicit
	dir := t.TempDir()
	c, err := cast.NewCast(plan, cast.Config{
		CastID:   id,
		SpecsDir: filepath.Join(repoRoot(t), "specs", "cli"),
		QuillDir: dir,
		Now:      fixedTime(time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)),
	})
	if err != nil {
		t.Fatalf("NewCast: %v", err)
	}
	return c, plan, dir
}

func lastSummary(t *testing.T, path string) *quill.CastSummaryRecord {
	t.Helper()
	entries, err := quill.ReadAll(path)
	if err != nil {
		t.Fatal(err)
	}
	last := entries[len(entries)-1]
	if last.EntryType != "cast_summary" || last.CastSummary == nil {
		t.Fatalf("last quill entry is not a cast summary: %+v", last)
	}
	return last.CastSummary
}

func TestRecall_ControlFileStopsBeforeNextStoop(t *testing.T) {
	c, _, dir := recallCast(t, "ctl", true)
	ag := &hookAgent{ScriptedAgent: agent.NewScriptedAgent([]agent.Action{readStep(), readStep(), readStep()})}
	ag.onObserve = func() {
		if err := cast.RequestRecall(dir, "ctl"); err != nil {
			t.Errorf("RequestRecall: %v", err)
		}
	}
	reason, err := c.Run(context.Background(), ag)
	if err != nil {
		t.Fatal(err)
	}
	if reason != cast.RecallExplicit || c.StoopCounter() != 1 {
		t.Errorf("reason=%q stoops=%d, want explicit after 1 stoop", reason, c.StoopCounter())
	}
	if s := lastSummary(t, c.QuillPath()); s.RecallReason != "explicit" || s.TotalStoops != 1 {
		t.Errorf("summary = %+v", s)
	}
	if _, err := os.Stat(c.RecallPath()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("recall file left behind: %v", err)
	}
}

func TestRecall_ExplicitFalseIgnoresControlFileAndRecordsInterrupt(t *testing.T) {
	c, _, dir := recallCast(t, "noexplicit", false)
	ag := &hookAgent{ScriptedAgent: agent.NewScriptedAgent([]agent.Action{readStep(), readStep()})}
	ag.onObserve = func() { _ = cast.RequestRecall(dir, "noexplicit") }
	reason, err := c.Run(context.Background(), ag)
	if err != nil {
		t.Fatal(err)
	}
	if reason != cast.RecallAgentComplete || c.StoopCounter() != 2 {
		t.Errorf("reason=%q stoops=%d, want agent_complete after 2 stoops", reason, c.StoopCounter())
	}

	c2, _, _ := recallCast(t, "noexplicit2", false)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	reason, err = c2.Run(ctx, agent.NewScriptedAgent([]agent.Action{readStep()}))
	if err != nil {
		t.Fatal(err)
	}
	if reason != cast.RecallInterrupted {
		t.Errorf("interrupt with explicit:false = %q, want interrupted", reason)
	}
}

func TestRecall_InterruptDuringNextActionWritesSummary(t *testing.T) {
	c, _, _ := recallCast(t, "midturn", true)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reason, err := c.Run(ctx, &failingAgent{ScriptedAgent: agent.NewScriptedAgent(nil), cancel: cancel})
	if err != nil {
		t.Fatalf("Run returned %v; an interrupted agent should end the cast, not fail it", err)
	}
	if reason != cast.RecallExplicit {
		t.Errorf("reason = %q, want explicit", reason)
	}
	if s := lastSummary(t, c.QuillPath()); s.RecallReason != "explicit" {
		t.Errorf("summary = %+v", s)
	}
}

func TestRequestRecall_Refusals(t *testing.T) {
	dir := t.TempDir()
	if err := cast.RequestRecall(dir, "../etc"); err == nil || !strings.Contains(err.Error(), "invalid cast ID") {
		t.Errorf("traversal ID: %v", err)
	}
	if err := cast.RequestRecall(dir, "nosuch"); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Errorf("unknown cast: %v", err)
	}

	c, _, cdir := recallCast(t, "ended", true)
	if _, err := c.Run(context.Background(), agent.NewScriptedAgent(nil)); err != nil {
		t.Fatal(err)
	}
	if err := cast.RequestRecall(cdir, "ended"); err == nil || !strings.Contains(err.Error(), "already ended (agent_complete)") {
		t.Errorf("ended cast: %v", err)
	}
}

func TestRecall_StaleControlFileClearedAtStart(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(cast.RecallPath(dir, "reused"), []byte("stale\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	plan := compileCastPlan(t, "example1_json_to_yaml.yaml")
	c, err := cast.NewCast(plan, cast.Config{
		CastID: "reused", SpecsDir: filepath.Join(repoRoot(t), "specs", "cli"), QuillDir: dir,
	})
	if err != nil {
		t.Fatal(err)
	}
	if r := c.CheckExplicitRecall(); r != "" {
		t.Errorf("a leftover recall file recalled the new cast: %q", r)
	}
	c.FinalizeQuill(cast.RecallAgentComplete)
}

// #56: Run drives casts only; a guard plan has no quarry.
func TestRun_RefusesGuardPlan(t *testing.T) {
	plan := compileCastPlan(t, "example1_json_to_yaml.yaml")
	plan.Mode = flightplan.PlanModeGuard
	c, err := cast.NewCast(plan, cast.Config{SpecsDir: filepath.Join(repoRoot(t), "specs", "cli"), QuillDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Run(context.Background(), agent.NewScriptedAgent(nil)); err == nil || !strings.Contains(err.Error(), "guard plan") {
		t.Errorf("Run on a guard plan: %v", err)
	}
}

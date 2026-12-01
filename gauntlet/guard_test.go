package gauntlet_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/playgroundlogic/lki/gauntlet"
	"github.com/playgroundlogic/lki/internal/cast"
	"github.com/playgroundlogic/lki/internal/flightplan"
	"github.com/playgroundlogic/lki/internal/quill"
)

func compileGuardPlan(t *testing.T) *flightplan.CastPlan {
	t.Helper()
	root := repoRoot(t)
	fp, err := flightplan.LoadFile(filepath.Join(root, "cmd", "flightplan-compile", "testdata", "guard_workspace.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := flightplan.Compile(fp, flightplan.CompileConfig{
		SpecsDir: filepath.Join(root, "specs", "cli"), CompilerVersion: "test", Guard: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

// #56: a guard session checks and quills every stoop and is never
// recalled, by thwarts, stoop count, usage, time or a recall request.
func TestGuardSession_PolicyAndAuditWithoutRecall(t *testing.T) {
	plan := compileGuardPlan(t)
	// Limits a cast would honor are ignored in guard mode.
	plan.Runtime.StoopLimit = 2
	plan.Runtime.TimeoutMS = 1
	dir := t.TempDir()
	base := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	s, err := gauntlet.StartSession(gauntlet.SessionConfig{
		Plan: gauntlet.PlanFromCompiled(plan), SpecsDir: filepath.Join(repoRoot(t), "specs", "cli"),
		QuillDir: dir, Now: fixedClock(base), Model: "claude-sonnet-5-5",
	})
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}
	if !s.IsGuard() || !strings.HasPrefix(s.CastID(), "guard-") {
		t.Fatalf("IsGuard=%v id=%q", s.IsGuard(), s.CastID())
	}

	read := map[string]any{"path": "/home/scott/src/configs-demo/configs/db.json", "encoding": "utf_8", "max_size": "10MB"}
	outside := map[string]any{"path": "/etc/passwd", "encoding": "utf_8", "max_size": "10MB"}
	if _, err := gauntlet.ReportUsage(s, gauntlet.Usage{InputTokens: 10_000_000}); err != nil {
		t.Fatal(err)
	}
	if err := cast.RequestRecall(dir, s.CastID()); err != nil {
		t.Fatal(err)
	}
	want := []gauntlet.Decision{gauntlet.Allowed, gauntlet.Thwarted, gauntlet.Thwarted, gauntlet.Allowed, gauntlet.Thwarted}
	for i, params := range []map[string]any{read, outside, outside, read, outside} {
		out, err := gauntlet.Stoop(s, "read_file", params)
		if err != nil {
			t.Fatalf("stoop %d: %v", i+1, err)
		}
		if out.Decision != want[i] || out.SessionStatus != gauntlet.Running {
			t.Errorf("stoop %d: decision=%s status=%v recall=%q, want %s and Running", i+1, out.Decision, out.SessionStatus, out.RecallReason, want[i])
		}
	}

	sum, err := gauntlet.EndSession(s, "")
	if err != nil {
		t.Fatal(err)
	}
	if sum.RecallReason != gauntlet.RecallSessionEnded || sum.TotalStoops != 5 || sum.ThwartedStoops != 3 {
		t.Errorf("summary = %+v", sum)
	}

	entries, err := quill.ReadAll(sum.QuillPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 6 {
		t.Fatalf("quill entries = %d, want 5 stoops and a summary", len(entries))
	}
	for _, e := range entries {
		if e.CastID != "" || e.Principal.SessionID != s.CastID() || !slices.Contains(e.Principal.Labels, "mode:guard") {
			t.Errorf("guard quill identity: cast_id=%q session_id=%q labels=%v", e.CastID, e.Principal.SessionID, e.Principal.Labels)
		}
	}
	if line := quill.SummaryLine(entries[0]); !strings.HasPrefix(line, "guard/"+s.CastID()+" stoop/01") {
		t.Errorf("summary line = %q", line)
	}
}

func TestPlan_IsGuard(t *testing.T) {
	if !gauntlet.PlanFromCompiled(compileGuardPlan(t)).IsGuard() {
		t.Error("guard plan not reported as guard")
	}
	if gauntlet.PlanFromCompiled(compilePlan(t, "example1_json_to_yaml.yaml")).IsGuard() {
		t.Error("cast plan reported as guard")
	}
}

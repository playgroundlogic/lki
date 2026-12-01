package cast_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/playgroundlogic/lki/internal/cast"
	"github.com/playgroundlogic/lki/internal/flightplan"
	"github.com/playgroundlogic/lki/internal/intentstub"
	"github.com/playgroundlogic/lki/internal/quill"
)

type countingExecutor struct{ n int }

func (c *countingExecutor) Execute(string, map[string]any) intentstub.Result {
	c.n++
	return intentstub.Result{Output: "ok"}
}

// v03Cast starts a session whose plan pins read_file@3.0.0, a spec at a
// temporarily supported format 0.3, so the session writes audit schema 0.3.
func v03Cast(t *testing.T, id, quillDir, previousLog string, exec *countingExecutor) *cast.Cast {
	t.Helper()
	dir := specsWithFakeV3(t)
	fp, err := flightplan.LoadFile(filepath.Join(repoRoot(t), "cmd", "flightplan-compile", "testdata", "example1_json_to_yaml.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := flightplan.Compile(fp, flightplan.CompileConfig{SpecsDir: dir, CompilerVersion: "test"})
	if err != nil {
		t.Fatal(err)
	}
	plan.AllowedIntents = []flightplan.IntentRecord{{Intent: "read_file", IntentVersion: "3.0.0"}}
	plan.OmittedIntents = nil
	c, err := cast.NewCast(plan, cast.Config{CastID: id, SpecsDir: dir, QuillDir: quillDir, Executor: exec,
		PreviousLog: previousLog, Now: fixedTime(time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC))})
	if err != nil {
		t.Fatal(err)
	}
	if c.FormatVersion() != "0.3" {
		t.Fatalf("session format %s, want 0.3", c.FormatVersion())
	}
	return c
}

var (
	readInside = map[string]any{"path": "/home/scott/src/configs-demo/configs/db.json", "encoding": "utf_8", "max_size": "10MB"}
	readSystem = map[string]any{"path": "/etc/passwd", "encoding": "utf_8", "max_size": "10MB"}
)

func TestAuditChain_V03Session(t *testing.T) {
	dir := t.TempDir()
	exec := &countingExecutor{}
	c := v03Cast(t, "chain", dir, "", exec)
	if r, _, err := c.ExecuteStoop("read_file", readInside); err != nil || !r.Allowed {
		t.Fatalf("allowed stoop: %+v %v", r, err)
	}
	if r, _, err := c.ExecuteStoop("read_file", readSystem); err != nil || r.Allowed {
		t.Fatalf("thwarted stoop: %+v %v", r, err)
	}
	c.FinalizeQuill(cast.RecallAgentComplete)

	entries, err := quill.ReadAll(c.QuillPath())
	if err != nil {
		t.Fatal(err)
	}
	// decision, execution, thwart, summary
	if len(entries) != 4 || entries[1].EntryType != "execution" || entries[1].DecisionEntryID != entries[0].EntryID {
		t.Fatalf("entries = %+v", entries)
	}
	for i, e := range entries {
		if e.SchemaVersion != "0.3" || e.SessionMode != "cast" {
			t.Errorf("entry %d: schema %q mode %q", i, e.SchemaVersion, e.SessionMode)
		}
		if i > 0 && e.PrevEntryID != entries[i-1].EntryID {
			t.Errorf("entry %d does not link to entry %d", i, i-1)
		}
	}
	if entries[3].CastSummary.EntryCount != 4 {
		t.Errorf("entry_count = %d", entries[3].CastSummary.EntryCount)
	}
	rep, err := quill.VerifyChain(c.QuillPath())
	if err != nil || rep.Status != "ok" || rep.Entries != 4 {
		t.Fatalf("VerifyChain = %+v %v", rep, err)
	}

	// Tampering with, removing or truncating entries is detected.
	data, _ := os.ReadFile(c.QuillPath())
	lines := strings.SplitAfter(strings.TrimSuffix(string(data), "\n"), "\n")
	check := func(name, content, want string) {
		t.Helper()
		p := filepath.Join(dir, name+".jsonl")
		os.WriteFile(p, []byte(content), 0o600)
		rep, err := quill.VerifyChain(p)
		if err != nil || rep.Status != want {
			t.Errorf("%s: %+v %v, want %s", name, rep, err, want)
		}
	}
	check("tampered", lines[0]+strings.Replace(lines[1], `"success"`, `"failure"`, 1)+lines[2]+lines[3], "broken")
	check("dropped", lines[0]+lines[2]+lines[3], "broken")
	check("truncated", lines[0]+lines[1]+lines[2], "incomplete")
	if exec.n != 1 {
		t.Errorf("executor ran %d times, want 1", exec.n)
	}
}

func TestAuditChain_FailsClosed(t *testing.T) {
	exec := &countingExecutor{}
	c := v03Cast(t, "closed", t.TempDir(), "", exec)
	c.FinalizeQuill(cast.RecallAgentComplete) // closes the log; later writes fail
	_, _, err := c.ExecuteStoop("read_file", readInside)
	if err == nil || !strings.Contains(err.Error(), "stoop not executed") {
		t.Errorf("ExecuteStoop with an unwritable log: %v", err)
	}
	if exec.n != 0 {
		t.Errorf("the command ran without its audit entry (%d executions)", exec.n)
	}
}

func TestAuditChain_GuardSegments(t *testing.T) {
	dir := t.TempDir()
	first := v03Cast(t, "seg1", dir, "", &countingExecutor{})
	first.ExecuteStoop("read_file", readInside)
	first.FinalizeQuill(cast.RecallSessionEnded)
	lastID, _ := quill.LastEntryID(first.QuillPath())

	second := v03Cast(t, "seg2", dir, first.QuillPath(), &countingExecutor{})
	second.ExecuteStoop("read_file", readInside)
	second.FinalizeQuill(cast.RecallSessionEnded)
	entries, _ := quill.ReadAll(second.QuillPath())
	if entries[0].Segment == nil || entries[0].Segment.Index != 1 || entries[0].Segment.PreviousLog != "seg1.jsonl" || entries[0].PrevEntryID != lastID {
		t.Fatalf("first entry of the continuing log: %+v", entries[0])
	}
	rep, err := quill.VerifyChain(second.QuillPath())
	if err != nil || rep.Status != "ok" || rep.Continues != "seg1.jsonl" {
		t.Errorf("VerifyChain(second) = %+v %v", rep, err)
	}
	// A format 0.2 session can't continue a log.
	plan := compileCastPlan(t, "example1_json_to_yaml.yaml")
	if _, err := cast.NewCast(plan, cast.Config{SpecsDir: filepath.Join(repoRoot(t), "specs", "cli"), QuillDir: dir, PreviousLog: first.QuillPath()}); err == nil {
		t.Error("PreviousLog accepted for a format 0.2 session")
	}
}

func TestAuditSchema02Unchained(t *testing.T) {
	dir := t.TempDir()
	plan := compileCastPlan(t, "example1_json_to_yaml.yaml")
	c, err := cast.NewCast(plan, cast.Config{CastID: "v02", SpecsDir: filepath.Join(repoRoot(t), "specs", "cli"), QuillDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	c.ExecuteStoop("read_file", readInside)
	c.FinalizeQuill(cast.RecallAgentComplete)
	entries, _ := quill.ReadAll(c.QuillPath())
	for _, e := range entries {
		if e.SchemaVersion != "0.2" || e.PrevEntryID != "" || e.SessionMode != "" {
			t.Errorf("schema 0.2 entry changed: %+v", e)
		}
	}
	if rep, _ := quill.VerifyChain(c.QuillPath()); rep.Status != "unchained" {
		t.Errorf("VerifyChain(v0.2 log) = %+v", rep)
	}
}

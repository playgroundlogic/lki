package quill_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/playgroundlogic/lki/internal/quill"
)

func TestEntryID_ContentAddressed(t *testing.T) {
	e := &quill.Entry{
		SchemaVersion: "0.2",
		Timestamp:     "2026-05-20T10:00:00.000Z",
		CastID:        "aabbccdd",
		StoopNumber:   1,
		Principal:     quill.PrincipalRecord{ID: "agent-1", SessionID: "sess-1", Labels: []string{}},
		Intent:        quill.IntentRecord{Name: "read_file", Version: "2.0.0"},
		IntentOutcome: "Allow",
	}

	// Write to temp file to trigger ID computation
	dir := t.TempDir()
	w, err := quill.NewWriter(filepath.Join(dir, "test.jsonl"))
	if err != nil {
		t.Fatalf("NewWriter: %v", err)
	}
	if err := w.Write(e); err != nil {
		t.Fatalf("Write: %v", err)
	}
	w.Close()

	if e.EntryID == "" {
		t.Fatal("EntryID not set after Write")
	}
	if !strings.HasPrefix(e.EntryID, "sha256:") {
		t.Errorf("EntryID doesn't start with sha256: prefix: %q", e.EntryID)
	}

	// Same entry → same ID (deterministic)
	e2 := &quill.Entry{
		SchemaVersion: "0.2",
		Timestamp:     "2026-05-20T10:00:00.000Z",
		CastID:        "aabbccdd",
		StoopNumber:   1,
		Principal:     quill.PrincipalRecord{ID: "agent-1", SessionID: "sess-1", Labels: []string{}},
		Intent:        quill.IntentRecord{Name: "read_file", Version: "2.0.0"},
		IntentOutcome: "Allow",
	}
	w2, _ := quill.NewWriter(filepath.Join(dir, "test2.jsonl"))
	w2.Write(e2)
	w2.Close()

	if e.EntryID != e2.EntryID {
		t.Errorf("EntryID not deterministic: %q vs %q", e.EntryID, e2.EntryID)
	}

	// Different content → different ID
	e3 := &quill.Entry{
		SchemaVersion: "0.2",
		Timestamp:     "2026-05-20T10:00:00.000Z",
		CastID:        "aabbccdd",
		StoopNumber:   2, // different stoop number
		Principal:     quill.PrincipalRecord{ID: "agent-1", SessionID: "sess-1", Labels: []string{}},
		Intent:        quill.IntentRecord{Name: "read_file", Version: "2.0.0"},
		IntentOutcome: "Allow",
	}
	w3, _ := quill.NewWriter(filepath.Join(dir, "test3.jsonl"))
	w3.Write(e3)
	w3.Close()

	if e.EntryID == e3.EntryID {
		t.Error("Different entries produced the same EntryID")
	}
}

func TestWriter_AppendOnlyJSONL(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cast.jsonl")

	w, err := quill.NewWriter(path)
	if err != nil {
		t.Fatalf("NewWriter: %v", err)
	}

	for i := 1; i <= 3; i++ {
		e := &quill.Entry{
			SchemaVersion: "0.2",
			Timestamp:     quill.Now(),
			CastID:        "testcast",
			StoopNumber:   i,
			Principal:     quill.PrincipalRecord{ID: "agent-1", SessionID: "sess-1", Labels: []string{}},
			Intent:        quill.IntentRecord{Name: "read_file", Version: "2.0.0"},
			IntentOutcome: "Allow",
		}
		if err := w.Write(e); err != nil {
			t.Fatalf("Write stoop %d: %v", i, err)
		}
	}
	w.Close()

	// Read back and verify JSONL format
	entries, err := quill.ReadAll(path)
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	if len(entries) != 3 {
		t.Errorf("ReadAll: got %d entries, want 3", len(entries))
	}
	for i, e := range entries {
		if e.StoopNumber != i+1 {
			t.Errorf("entry[%d].StoopNumber: got %d, want %d", i, e.StoopNumber, i+1)
		}
		if e.EntryID == "" {
			t.Errorf("entry[%d].EntryID is empty", i)
		}
	}

	// Verify raw file is valid JSONL
	data, _ := os.ReadFile(path)
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 3 {
		t.Errorf("JSONL lines: got %d, want 3", len(lines))
	}
	for i, line := range lines {
		var obj map[string]any
		if err := json.Unmarshal([]byte(line), &obj); err != nil {
			t.Errorf("line %d not valid JSON: %v", i, err)
		}
	}
}

func TestSummaryLine_Allow(t *testing.T) {
	e := &quill.Entry{
		CastID:        "8f2a3b4c",
		StoopNumber:   3,
		IntentOutcome: "Allow",
		PDPDecisions: []quill.PDPDecisionRecord{{
			CapabilitySource: "filesystem[0]",
			CedarRequest: quill.CedarRequest{
				Action:   `Lki::Action::"Filesystem::Write"`,
				Resource: `Lki::FilePath::"/home/scott/src/configs-demo/configs/db.yaml"`,
			},
			Decision:             "Allow",
			EvaluationDurationMS: 4,
		}},
		Execution: &quill.ExecutionRecord{DurationMS: 4},
	}
	line := quill.SummaryLine(e)
	if !strings.Contains(line, "cast/8f2a3b4c") {
		t.Errorf("missing cast ID: %q", line)
	}
	if !strings.Contains(line, "stoop/03") {
		t.Errorf("missing stoop number: %q", line)
	}
	if !strings.Contains(line, "Filesystem::Write") {
		t.Errorf("missing action: %q", line)
	}
	if !strings.Contains(line, "ALLOW") {
		t.Errorf("missing ALLOW: %q", line)
	}
}

func TestSummaryLine_Thwart(t *testing.T) {
	e := &quill.Entry{
		CastID:        "8f2a3b4c",
		StoopNumber:   8,
		IntentOutcome: "Deny",
		PDPDecisions: []quill.PDPDecisionRecord{{
			CapabilitySource: "network[0]",
			CedarRequest: quill.CedarRequest{
				Action:   `Lki::Action::"Network::Outbound"`,
				Resource: `Lki::Host::"api.openai.com"`,
			},
			Decision:             "Deny",
			DeterminingPolicies:  []string{"no-network-permitted"},
			EvaluationDurationMS: 1,
		}},
	}
	line := quill.SummaryLine(e)
	if !strings.Contains(line, "THWART") {
		t.Errorf("missing THWART: %q", line)
	}
	if !strings.Contains(line, "no-network-permitted") {
		t.Errorf("missing policy name: %q", line)
	}
}

func TestNow(t *testing.T) {
	ts := quill.Now()
	if !strings.HasSuffix(ts, "Z") {
		t.Errorf("Now() not UTC: %q", ts)
	}
	// Should have milliseconds: T10:00:00.000Z
	if !strings.Contains(ts, ".") {
		t.Errorf("Now() missing milliseconds: %q", ts)
	}
}

func TestNowFrom(t *testing.T) {
	fixed := time.Date(2026, 5, 20, 10, 0, 0, 123000000, time.UTC)
	ts := quill.NowFrom(fixed)
	if ts != "2026-05-20T10:00:00.123Z" {
		t.Errorf("NowFrom: got %q, want 2026-05-20T10:00:00.123Z", ts)
	}
}

func TestCastSummaryLine(t *testing.T) {
	e := &quill.Entry{
		CastID:    "8f2a3b4c",
		EntryType: "cast_summary",
		CastSummary: &quill.CastSummaryRecord{
			RecallReason: "thwarted_stoop",
		},
	}
	line := quill.SummaryLine(e)
	if !strings.Contains(line, "recall") {
		t.Errorf("missing recall: %q", line)
	}
	if !strings.Contains(line, "thwarted_stoop") {
		t.Errorf("missing recall reason: %q", line)
	}
}

// A thwart's summary line names the denying decision, not the first one.
func TestSummaryLine_ThwartNamesDenyingPolicy(t *testing.T) {
	e := &quill.Entry{
		CastID: "c", StoopNumber: 5, IntentOutcome: "Deny",
		PDPDecisions: []quill.PDPDecisionRecord{
			{Decision: "Allow", DeterminingPolicies: []string{"policy14"},
				CedarRequest: quill.CedarRequest{Action: `Lki::Action::"Filesystem::Write"`, Resource: `Lki::FilePath::"/ws/a.yaml"`}},
			{Decision: "Deny", DeterminingPolicies: []string{"policy21"},
				CedarRequest: quill.CedarRequest{Action: `Lki::Action::"Filesystem::Write"`, Resource: `Lki::FilePath::"/ws"`}},
		},
	}
	line := quill.SummaryLine(e)
	if !strings.Contains(line, "policy: policy21") || strings.Contains(line, "policy14") {
		t.Errorf("summary line names the wrong policy: %q", line)
	}
	if !strings.Contains(line, "Filesystem::Write /ws ") {
		t.Errorf("summary line names the wrong resource: %q", line)
	}
}

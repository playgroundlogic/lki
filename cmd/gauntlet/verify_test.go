package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/playgroundlogic/lki/internal/quill"
)

// #159: gauntlet quills --verify checks a schema 0.3 chain.
func TestQuillsVerify(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "v.jsonl")
	w, err := quill.NewChainWriter(path)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 2; i++ {
		w.Write(&quill.Entry{SchemaVersion: "0.3", StoopNumber: i, IntentOutcome: "Allow"})
	}
	w.Write(&quill.Entry{SchemaVersion: "0.3", EntryType: "cast_summary", IntentOutcome: "Allow", CastSummary: &quill.CastSummaryRecord{EntryCount: w.Count() + 1}})
	w.Close()

	out, _, code := runGauntlet(t, "quills", "--cast", "v", "--quill-dir", dir, "--verify")
	if code != 0 || !strings.Contains(out, ": ok (3 entries)") {
		t.Errorf("verify ok log: code=%d out=%q", code, out)
	}
	data, _ := os.ReadFile(path)
	os.WriteFile(path, []byte(strings.Replace(string(data), `"stoop_number":2`, `"stoop_number":9`, 1)), 0o600)
	out, _, code = runGauntlet(t, "quills", "--cast", "v", "--quill-dir", dir, "--verify")
	if code != 1 || !strings.Contains(out, "broken") || !strings.Contains(out, "line 2") {
		t.Errorf("verify tampered log: code=%d out=%q", code, out)
	}
}

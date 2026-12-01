package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/playgroundlogic/lki/internal/cast"
)

// #65: `gauntlet recall` writes the control file for a running cast and
// refuses an unknown one.
func TestRecallSubcommand(t *testing.T) {
	dir := t.TempDir()
	_, stderr, code := runGauntlet(t, "recall", "--cast", "nosuch", "--quill-dir", dir)
	if code != 1 || !strings.Contains(stderr, "does not exist") {
		t.Errorf("unknown cast: code=%d stderr=%s", code, stderr)
	}

	if err := os.WriteFile(filepath.Join(dir, "running.jsonl"), []byte(`{"cast_id":"running"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, stderr, code = runGauntlet(t, "recall", "--cast", "running", "--quill-dir", dir)
	if code != 0 {
		t.Fatalf("recall: code=%d stderr=%s", code, stderr)
	}
	if _, err := os.Stat(cast.RecallPath(dir, "running")); err != nil {
		t.Errorf("control file not written: %v", err)
	}
}

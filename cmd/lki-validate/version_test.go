package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/playgroundlogic/lki/internal/validate"
)

// Tests for #64: unsupported lki_version files are reported, not dropped.

func TestCheckPaths_ExplicitOlderVersionIsAnError(t *testing.T) {
	res, err := checkPaths([]string{filepath.Join(repoRoot(t), "specs", "cli", "read_file", "v1.0.0.yaml")}, validate.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if !res.issues.HasErrors() {
		t.Fatalf("no error for an explicitly named v0.1 spec: %+v", res)
	}
	if !strings.Contains(res.issues.Errors()[0].Message, `"0.1"`) {
		t.Errorf("error does not name the version: %s", res.issues.Errors()[0].Message)
	}
}

func TestCheckPaths_DirectoryCountsOlderAndWarnsOnUnknown(t *testing.T) {
	res, err := checkPaths([]string{filepath.Join(repoRoot(t), "specs", "cli")}, validate.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if res.skippedOlder == 0 {
		t.Error("directory walk did not count the v1.0.0 specs")
	}
	for _, i := range res.issues {
		if strings.Contains(i.Message, `"0.1"`) {
			t.Errorf("known-older version produced an issue: %s", i)
		}
	}

	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "future.yaml"), []byte("lki_version: \"9.9\"\nspec:\n  intent: x\n"), 0o644)
	res, err = checkPaths([]string{dir}, validate.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.issues.Warnings()) != 1 || !strings.Contains(res.issues.Warnings()[0].Message, `"9.9"`) {
		t.Errorf("unknown version not warned about: %+v", res.issues)
	}
}

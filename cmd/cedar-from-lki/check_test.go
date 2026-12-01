package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Tests for #63: --check and --diff compare without writing.

func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestCheck_CleanTree(t *testing.T) {
	root := repoRoot(t)
	differing, err := run(filepath.Join(root, "specs", "cli"), filepath.Join(root, "projections"), "0.2", modeCheck, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if len(differing) != 0 {
		t.Errorf("committed projections differ: %v", differing)
	}
}

func TestCheckAndDiff_EditedProjection(t *testing.T) {
	root := repoRoot(t)
	out := t.TempDir()
	copyTree(t, filepath.Join(root, "projections"), out)
	edited := filepath.Join(out, "fetch_url", "v2.0.0", "policies.cedar")
	data, _ := os.ReadFile(edited)
	os.WriteFile(edited, []byte(strings.Replace(string(data), "forbid", "permit", 1)), 0o644)
	before, _ := os.ReadFile(edited)

	differing, err := run(filepath.Join(root, "specs", "cli"), out, "0.2", modeCheck, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if len(differing) != 1 || differing[0] != edited {
		t.Fatalf("differing = %v, want [%s]", differing, edited)
	}
	if after, _ := os.ReadFile(edited); !bytes.Equal(after, before) {
		t.Error("--check rewrote a file")
	}

	var diff bytes.Buffer
	if _, err := run(filepath.Join(root, "specs", "cli"), out, "0.2", modeDiff, &diff); err != nil {
		t.Fatal(err)
	}
	d := diff.String()
	for _, want := range []string{"--- " + edited + " (committed)", "@@ -", "\n-permit", "\n+forbid"} {
		if !strings.Contains(d, want) {
			t.Errorf("diff lacks %q:\n%s", want, d)
		}
	}
}

func TestUnifiedDiff_Equal(t *testing.T) {
	if d := unifiedDiff("a", "b", "x\ny\n", "x\ny\n"); d != "" {
		t.Errorf("equal inputs produced a diff: %q", d)
	}
}

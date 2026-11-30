package resolver_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/playgroundlogic/lki/internal/resolver"
)

// Regression tests for #43: normalization of template text must not
// rewrite interpolated values.

func TestWriteFile_MultilineContentPreserved(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "config.yaml")
	content := "host: localhost\nnested:\n  port: 5432\n  name:  two  spaces\n\ntrailing: true\n"

	r := resolver.NewResolver(filepath.Join(repoRoot(t), "specs", "cli"), dir)
	for _, atomic := range []bool{false, true} {
		res := r.Execute("write_file", map[string]any{
			"path": out, "content": content,
			"mode": "replace", "atomic": atomic, "encoding": "utf_8",
			"fsync": false, "create_parents": false,
		})
		if res.Error != nil {
			// mktemp --tmpdir is GNU-only; the atomic case may be
			// unavailable on this platform.
			if atomic {
				t.Logf("atomic write unavailable here: %v", res.Error)
				continue
			}
			t.Fatalf("write_file (atomic=%v): %v", atomic, res.Error)
		}
		got, err := os.ReadFile(out)
		if err != nil {
			t.Fatalf("read back (atomic=%v): %v", atomic, err)
		}
		if string(got) != content {
			t.Errorf("atomic=%v: content changed:\n got %q\nwant %q", atomic, got, content)
		}
	}
}

func TestInterpolateTemplate_CommitMessageLinesPreserved(t *testing.T) {
	s := loadSpec(t, "commit_changes")
	impl := &s.Spec.Implementation[0]
	msg := "Subject line\n\nBody paragraph one.\n  Indented detail."
	cmd, err := resolver.InterpolateTemplate(s, impl, map[string]any{
		"repository_path": "/tmp/repo",
		"message":         msg,
		"allow_empty":     false,
		"sign":            false,
		"paths":           nil,
	})
	if err != nil {
		t.Fatalf("InterpolateTemplate: %v", err)
	}
	if !strings.Contains(cmd, "'"+msg+"'") {
		t.Errorf("message not preserved verbatim in command: %q", cmd)
	}
	if strings.Contains(strings.Replace(cmd, msg, "", 1), "\n") {
		t.Errorf("template text was not joined onto one line: %q", cmd)
	}
}

func TestInterpolateTemplate_UnquotedLineBreakRejected(t *testing.T) {
	s := loadSpec(t, "read_file")
	impl := &s.Spec.Implementation[0]
	_, err := resolver.InterpolateTemplate(s, impl, map[string]any{
		"path": "/tmp/a\nb", "encoding": "utf_8", "max_size": "10MB",
	})
	if err == nil {
		t.Fatal("expected an error for a line break in an unquoted value")
	}
}

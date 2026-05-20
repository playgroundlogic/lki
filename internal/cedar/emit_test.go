package cedar_test

import (
	"path/filepath"
	"runtime"
	"testing"

	"github.com/playgroundlogic/lki/internal/cedar"
	"github.com/playgroundlogic/lki/internal/projection"
	"github.com/playgroundlogic/lki/internal/spec"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	_, thisFile, _, _ := runtime.Caller(0)
	// thisFile = .../internal/cedar/emit_test.go; root is two levels up
	return filepath.Join(filepath.Dir(thisFile), "..", "..")
}

func TestEmitSchema_FetchURL(t *testing.T) {
	root := repoRoot(t)
	s, err := spec.LoadFile(filepath.Join(root, "specs", "cli", "fetch_url", "v2.0.0.yaml"))
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	schema, err := projection.ProjectSchema(s)
	if err != nil {
		t.Fatalf("ProjectSchema: %v", err)
	}
	got := cedar.EmitSchema(schema)
	t.Logf("--- fetch_url schema output ---\n%s", got)
}

func TestEmitSchema_CommitChanges(t *testing.T) {
	root := repoRoot(t)
	s, err := spec.LoadFile(filepath.Join(root, "specs", "cli", "commit_changes", "v2.0.0.yaml"))
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	schema, err := projection.ProjectSchema(s)
	if err != nil {
		t.Fatalf("ProjectSchema: %v", err)
	}
	got := cedar.EmitSchema(schema)
	t.Logf("--- commit_changes schema output ---\n%s", got)
}

func TestEmitPolicies_FetchURL(t *testing.T) {
	root := repoRoot(t)
	s, err := spec.LoadFile(filepath.Join(root, "specs", "cli", "fetch_url", "v2.0.0.yaml"))
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	ps, err := projection.ProjectPolicies(s)
	if err != nil {
		t.Fatalf("ProjectPolicies: %v", err)
	}
	got := cedar.EmitPolicies(ps)
	t.Logf("--- fetch_url policies output ---\n%s", got)
}

func TestEmitPolicies_CommitChanges(t *testing.T) {
	root := repoRoot(t)
	s, err := spec.LoadFile(filepath.Join(root, "specs", "cli", "commit_changes", "v2.0.0.yaml"))
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	ps, err := projection.ProjectPolicies(s)
	if err != nil {
		t.Fatalf("ProjectPolicies: %v", err)
	}
	got := cedar.EmitPolicies(ps)
	t.Logf("--- commit_changes policies output ---\n%s", got)
}

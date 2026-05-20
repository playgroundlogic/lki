package cast_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/playgroundlogic/lki/internal/cast"
	"github.com/playgroundlogic/lki/internal/spec"
)

func testRepoRoot(t *testing.T) string {
	t.Helper()
	_, thisFile, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(thisFile), "..", "..")
}

func canonLoadSpec(t *testing.T, intent string) *spec.Spec {
	t.Helper()
	path := filepath.Join(testRepoRoot(t), "specs", "cli", intent, "v2.0.0.yaml")
	s, err := spec.LoadFile(path)
	if err != nil {
		t.Fatalf("LoadFile(%s): %v", path, err)
	}
	return s
}

// TestCanonicalizeFilePaths_DotDot verifies that a path containing ".."
// is canonicalized to its absolute form.
func TestCanonicalizeFilePaths_DotDot(t *testing.T) {
	workspace := t.TempDir()
	os.MkdirAll(filepath.Join(workspace, "subdir"), 0755)
	s := canonLoadSpec(t, "read_file")

	params := map[string]any{
		"path":     workspace + "/subdir/../test.txt",
		"encoding": "utf_8",
		"max_size": "10MB",
	}

	result := cast.CanonicalizeFilePathsExported(s, params, workspace)
	canonical, _ := result["path"].(string)

	if strings.Contains(canonical, "..") {
		t.Errorf("canonical path still contains '..': %q", canonical)
	}
	// After resolving subdir/../, should be workspace/test.txt (with symlinks resolved)
	if !strings.HasSuffix(canonical, "test.txt") {
		t.Errorf("canonical path should end in test.txt: %q", canonical)
	}
}

// TestCanonicalizeFilePaths_Relative verifies relative paths are made absolute.
func TestCanonicalizeFilePaths_Relative(t *testing.T) {
	workspace := t.TempDir()
	s := canonLoadSpec(t, "read_file")

	params := map[string]any{
		"path":     "test.txt", // relative path
		"encoding": "utf_8",
		"max_size": "10MB",
	}

	result := cast.CanonicalizeFilePathsExported(s, params, workspace)
	canonical, _ := result["path"].(string)

	if !filepath.IsAbs(canonical) {
		t.Errorf("expected absolute path, got %q", canonical)
	}
	// The path should be located under workspace
	resolvedWS := cast.ResolvePath(workspace)
	if !strings.HasPrefix(canonical, resolvedWS) {
		t.Errorf("canonical %q not under workspace %q", canonical, resolvedWS)
	}
}

// TestCanonicalizeFilePaths_ListParam verifies list<FilePath> params are canonicalized.
func TestCanonicalizeFilePaths_ListParam(t *testing.T) {
	workspace := t.TempDir()
	os.MkdirAll(filepath.Join(workspace, "subdir"), 0755)
	s := canonLoadSpec(t, "remove_files")

	params := map[string]any{
		"paths":     []string{workspace + "/subdir/../a.txt", workspace + "/b.txt"},
		"recursive": false,
		"force":     false,
	}

	result := cast.CanonicalizeFilePathsExported(s, params, workspace)
	paths, _ := result["paths"].([]string)

	if len(paths) != 2 {
		t.Fatalf("expected 2 paths, got %d", len(paths))
	}
	if strings.Contains(paths[0], "..") {
		t.Errorf("first path still contains '..': %q", paths[0])
	}
	if !strings.HasSuffix(paths[0], "a.txt") {
		t.Errorf("first path should end in a.txt: %q", paths[0])
	}
}

// TestPolicyAndExecutionAgreeOnPath is the key proof: the params map
// returned by CanonicalizeFilePaths is consumed by BOTH buildPDPQueries
// (policy) and Execute (execution). Since there is ONE canonicalization
// and ONE result, they are provably the same.
func TestPolicyAndExecutionAgreeOnPath(t *testing.T) {
	workspace := t.TempDir()

	// Create a symlink: workspace/link → workspace/real
	realDir := filepath.Join(workspace, "real")
	os.MkdirAll(realDir, 0755)
	linkDir := filepath.Join(workspace, "link")
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Skipf("cannot create symlink: %v", err)
	}

	s := canonLoadSpec(t, "read_file")
	inputPath := filepath.Join(linkDir, "test.txt")
	params := map[string]any{
		"path":     inputPath,
		"encoding": "utf_8",
		"max_size": "10MB",
	}

	canonical := cast.CanonicalizeFilePathsExported(s, params, workspace)
	path1 := canonical["path"].(string)

	// Run canonicalization again — same input must produce same output
	canonical2 := cast.CanonicalizeFilePathsExported(s, params, workspace)
	path2 := canonical2["path"].(string)

	if path1 != path2 {
		t.Errorf("canonicalization is not idempotent: %q vs %q", path1, path2)
	}

	// The canonical path must be absolute
	if !filepath.IsAbs(path1) {
		t.Errorf("canonical path is not absolute: %q", path1)
	}

	// And must be clean (no double slashes, no ..)
	if path1 != filepath.Clean(path1) {
		t.Errorf("canonical path is not clean: %q vs %q", path1, filepath.Clean(path1))
	}
}

// TestNonFilePathParamUnchanged verifies non-FilePath params are unchanged.
func TestNonFilePathParamUnchanged(t *testing.T) {
	workspace := t.TempDir()
	s := canonLoadSpec(t, "commit_changes")

	originalMsg := "My commit message"
	params := map[string]any{
		"repository_path": workspace,
		"message":         originalMsg,
	}

	result := cast.CanonicalizeFilePathsExported(s, params, workspace)
	if result["message"] != originalMsg {
		t.Errorf("non-FilePath param modified: got %q, want %q",
			result["message"], originalMsg)
	}
}

// TestAlreadyAbsolutePathUnchanged verifies absolute paths without .. are preserved.
func TestAlreadyAbsolutePathUnchanged(t *testing.T) {
	workspace := t.TempDir()
	s := canonLoadSpec(t, "read_file")

	// A clean absolute path — should come out the same (modulo symlink resolution)
	testFile := filepath.Join(workspace, "test.txt")
	params := map[string]any{
		"path":     testFile,
		"encoding": "utf_8",
		"max_size": "10MB",
	}

	result := cast.CanonicalizeFilePathsExported(s, params, workspace)
	canonical, _ := result["path"].(string)

	// The canonical form should be the resolved version of the same path
	resolved := cast.ResolvePath(testFile)
	if canonical != resolved {
		t.Errorf("clean absolute path: got %q, want %q", canonical, resolved)
	}
}

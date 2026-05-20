package spec

import (
	"errors"
	"path/filepath"
	"testing"
)

// repoRoot returns the path to the lki repo root relative to this
// test file. Tests use it to load actual specs as fixtures.
func repoRoot(t *testing.T) string {
	t.Helper()
	// This file lives at internal/spec/parse_test.go; repo root is two levels up.
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("repoRoot: %v", err)
	}
	return root
}

func TestLoadFile_FetchURL_v2(t *testing.T) {
	path := filepath.Join(repoRoot(t), "specs", "cli", "fetch_url", "v2.0.0.yaml")
	s, err := LoadFile(path)
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}

	if got, want := s.LKIVersion, "0.2"; got != want {
		t.Errorf("LKIVersion: got %q, want %q", got, want)
	}
	if got, want := s.Spec.Intent, "fetch_url"; got != want {
		t.Errorf("Intent: got %q, want %q", got, want)
	}
	if got, want := s.Spec.IntentVersion, "2.0.0"; got != want {
		t.Errorf("IntentVersion: got %q, want %q", got, want)
	}
	if got, want := s.Path, path; got != want {
		t.Errorf("Path: got %q, want %q", got, want)
	}

	// Verify some signature shape
	if n := len(s.Spec.Signature.Inputs); n != 6 {
		t.Errorf("Inputs count: got %d, want 6", n)
	}

	// timeout is the one resource-bound parameter
	var found bool
	for _, p := range s.Spec.Signature.Inputs {
		if p.Name == "timeout" {
			if !p.IsResourceBound {
				t.Errorf("timeout: IsResourceBound = false, want true")
			}
			if p.Type != "Duration@1.x" {
				t.Errorf("timeout type: got %q, want Duration@1.x", p.Type)
			}
			found = true
		}
	}
	if !found {
		t.Error("timeout parameter not found in inputs")
	}

	// Capability shape
	if n := len(s.Spec.Capability.Network); n != 1 {
		t.Errorf("Network capability count: got %d, want 1", n)
	}
	if n := len(s.Spec.Capability.Filesystem); n != 1 {
		t.Errorf("Filesystem capability count: got %d, want 1", n)
	}
	if got := s.Spec.Capability.Network[0].Purpose; got != "user_facing" {
		t.Errorf("Network purpose: got %q, want user_facing", got)
	}
	if got := s.Spec.Capability.Filesystem[0].RequiredIf; got != "output is not null" {
		t.Errorf("Filesystem required_if: got %q, want %q", got, "output is not null")
	}

	// Two implementations (curl + wget) with different priorities
	if n := len(s.Spec.Implementation); n != 2 {
		t.Fatalf("Implementation count: got %d, want 2", n)
	}
	if s.Spec.Implementation[0].Priority <= s.Spec.Implementation[1].Priority {
		t.Errorf("Implementation order: first priority %d should be > second %d",
			s.Spec.Implementation[0].Priority, s.Spec.Implementation[1].Priority)
	}

	// Examples and anti-patterns present
	if n := len(s.Spec.Examples); n < 3 {
		t.Errorf("Examples count: got %d, want >= 3", n)
	}
	if n := len(s.Spec.AntiPatterns); n < 2 {
		t.Errorf("AntiPatterns count: got %d, want >= 2", n)
	}
}

func TestLoadFile_CommitChanges_v2(t *testing.T) {
	path := filepath.Join(repoRoot(t), "specs", "cli", "commit_changes", "v2.0.0.yaml")
	s, err := LoadFile(path)
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}

	if got, want := s.Spec.Intent, "commit_changes"; got != want {
		t.Errorf("Intent: got %q, want %q", got, want)
	}

	// commit_changes exercises every major capability category
	if n := len(s.Spec.Capability.Filesystem); n < 2 {
		t.Errorf("Filesystem count: got %d, want >= 2 (read + write on .git)", n)
	}
	if n := len(s.Spec.Capability.StateMutation); n < 1 {
		t.Errorf("StateMutation count: got %d, want >= 1", n)
	}
	if n := len(s.Spec.Capability.Process); n < 1 {
		t.Errorf("Process count: got %d, want >= 1", n)
	}

	// Three-axis state mutation
	sm := s.Spec.Capability.StateMutation[0]
	if got := sm.Visibility; got != "immediate" {
		t.Errorf("StateMutation visibility: got %q, want immediate", got)
	}
	if got := sm.Durability; got != "committed" {
		t.Errorf("StateMutation durability: got %q, want committed", got)
	}
	if got := sm.Reversibility; got != "reversible_until_remote_sync" {
		t.Errorf("StateMutation reversibility: got %q, want reversible_until_remote_sync", got)
	}

	// Has working_directory in its implementation (not cd-and pattern)
	impl := s.Spec.Implementation[0]
	if impl.WorkingDirectory == "" {
		t.Error("Implementation[0].WorkingDirectory is empty; should be {repository_path}")
	}

	// PerSpec types include CommitResult
	if _, ok := s.Spec.Types["CommitResult"]; !ok {
		t.Error("Types: expected CommitResult to be declared per-spec")
	}
}

func TestLoadDir(t *testing.T) {
	specsDir := filepath.Join(repoRoot(t), "specs")
	specs, err := LoadDir(specsDir)
	if err != nil {
		t.Fatalf("LoadDir: %v", err)
	}

	// Expect 7 specs: 7 intents × 1 supported version (v0.2).
	// v1.0.0 specs (lki_version "0.1") are skipped silently via ErrUnsupportedFormatVersion.
	if n := len(specs); n != 7 {
		t.Errorf("LoadDir count: got %d, want 7 (7 intents × 1 supported version)", n)
	}

	// Verify each intent appears exactly once (the v2.0.0 file)
	intents := map[string]int{}
	for _, s := range specs {
		intents[s.Spec.Intent]++
	}
	expectedIntents := []string{
		"fetch_url", "read_file", "grep_files", "list_directory",
		"remove_files", "commit_changes", "write_file",
	}
	for _, name := range expectedIntents {
		if intents[name] != 1 {
			t.Errorf("intent %s: got %d specs, want 1", name, intents[name])
		}
	}
}

func TestLoadFile_UnsupportedVersion(t *testing.T) {
	// v1.0.0 specs have lki_version "0.1" which is not supported by the v0.2 parser.
	path := filepath.Join(repoRoot(t), "specs", "cli", "fetch_url", "v1.0.0.yaml")
	_, err := LoadFile(path)
	if err == nil {
		t.Fatal("expected error for unsupported format version, got nil")
	}
	if !errors.Is(err, ErrUnsupportedFormatVersion) {
		t.Errorf("expected ErrUnsupportedFormatVersion, got: %v", err)
	}
}

func TestIsSupportedFormatVersion(t *testing.T) {
	if !IsSupportedFormatVersion("0.2") {
		t.Error("0.2 should be supported")
	}
	if IsSupportedFormatVersion("0.1") {
		t.Error("0.1 should not be supported by this parser version")
	}
	if IsSupportedFormatVersion("0.3") {
		t.Error("0.3 should not be supported yet")
	}
}

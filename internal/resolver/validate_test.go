package resolver_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/playgroundlogic/lki/internal/resolver"
	"github.com/playgroundlogic/lki/internal/spec"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	_, thisFile, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(thisFile), "..", "..")
}

func loadSpec(t *testing.T, intent string) *spec.Spec {
	t.Helper()
	path := filepath.Join(repoRoot(t), "specs", "cli", intent, "v2.0.0.yaml")
	s, err := spec.LoadFile(path)
	if err != nil {
		t.Fatalf("LoadFile(%s): %v", path, err)
	}
	return s
}

func validationFile(t *testing.T) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "test.txt")
	if err := os.WriteFile(file, []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestValidate_ReadFile_Valid(t *testing.T) {
	s := loadSpec(t, "read_file")
	params := map[string]any{
		"path":     validationFile(t),
		"encoding": "utf_8",
		"max_size": "10MB",
	}
	result := resolver.ValidateParameters(s, params)
	if !result.Valid {
		t.Errorf("expected valid, got errors: %v", result.Errors)
	}
}

func TestValidate_ReadFile_MissingRequired(t *testing.T) {
	s := loadSpec(t, "read_file")
	params := map[string]any{
		// "path" is required and missing
		"encoding": "utf_8",
	}
	result := resolver.ValidateParameters(s, params)
	if result.Valid {
		t.Error("expected invalid (missing required path)")
	}
	found := false
	for _, e := range result.Errors {
		if e.Parameter == "path" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected error for 'path', got: %v", result.Errors)
	}
}

func TestValidate_DefaultsApplied(t *testing.T) {
	s := loadSpec(t, "read_file")
	params := map[string]any{
		"path": validationFile(t),
		// encoding and max_size have defaults
	}
	result := resolver.ValidateParameters(s, params)
	if !result.Valid {
		t.Errorf("expected valid with defaults, got: %v", result.Errors)
	}
	// Defaults should be applied
	if params["encoding"] == nil {
		t.Error("encoding default not applied")
	}
}

func TestValidate_FetchURL_Valid(t *testing.T) {
	s := loadSpec(t, "fetch_url")
	params := map[string]any{
		"url":     "https://api.example.com/data",
		"timeout": "30s",
	}
	result := resolver.ValidateParameters(s, params)
	if !result.Valid {
		t.Errorf("expected valid, got: %v", result.Errors)
	}
}

func TestValidate_CommitChanges_Valid(t *testing.T) {
	s := loadSpec(t, "commit_changes")
	repo := t.TempDir()
	if out, err := exec.Command("git", "-C", repo, "init", "-b", "main").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	params := map[string]any{
		"repository_path": repo,
		"message":         "Test commit",
	}
	result := resolver.ValidateParameters(s, params)
	if !result.Valid {
		t.Errorf("expected valid, got: %v", result.Errors)
	}
}

func TestValidate_CommitChanges_EmptyMessage(t *testing.T) {
	s := loadSpec(t, "commit_changes")
	params := map[string]any{
		"repository_path": "/tmp/repo",
		"message":         "",
	}
	result := resolver.ValidateParameters(s, params)
	// Empty message should fail resolver constraints (non-empty required)
	if result.Valid {
		t.Error("expected invalid for empty message")
	}
}

func TestValidate_ResolverConstraint_ShellMetacharacters(t *testing.T) {
	s := loadSpec(t, "commit_changes")
	params := map[string]any{
		"repository_path": "/tmp/repo; rm -rf /",
		"message":         "legit message",
	}
	result := resolver.ValidateParameters(s, params)
	if result.Valid {
		t.Error("expected invalid for shell metacharacters in path")
	}
}

func TestValidate_ResolverConstraint_ChecksEveryPath(t *testing.T) {
	s := loadSpec(t, "remove_files")
	for _, paths := range []any{
		[]string{"valid path", "bad*path"},
		[]any{"valid path", "bad\npath"},
	} {
		result := resolver.ValidateParameters(s, map[string]any{"paths": paths})
		if result.Valid {
			t.Errorf("accepted invalid path list %q", paths)
		}
	}
}

func TestValidate_EnumValidation(t *testing.T) {
	s := loadSpec(t, "read_file")
	params := map[string]any{
		"path":     validationFile(t),
		"encoding": "invalid_encoding", // not in enum
	}
	result := resolver.ValidateParameters(s, params)
	if result.Valid {
		t.Error("expected invalid for bad enum value")
	}
}

func TestValidate_ErrorString(t *testing.T) {
	result := resolver.ValidationResult{
		Valid: false,
		Errors: []resolver.ValidationError{
			{Parameter: "path", Message: "missing"},
		},
	}
	if result.Error() == "" {
		t.Error("ValidationResult.Error() should be non-empty for invalid result")
	}
}

package main

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/playgroundlogic/lki/internal/spec"
	"github.com/playgroundlogic/lki/internal/validate"
)

func testdataPath(t *testing.T, name string) string {
	t.Helper()
	_, thisFile, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(thisFile), "testdata", name)
}

func repoRoot(t *testing.T) string {
	t.Helper()
	_, thisFile, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(thisFile), "..", "..")
}

func validateFile(t *testing.T, path string) validate.Issues {
	t.Helper()
	s, err := spec.LoadFile(path)
	if err != nil {
		// LoadFile returning an error for unsupported version is itself the issue.
		return validate.Issues{{
			Severity: validate.Error,
			File:     path,
			Section:  "Chapter 3",
			Message:  err.Error(),
		}}
	}
	return validate.Validate(s, validate.Config{})
}

func assertError(t *testing.T, issues validate.Issues, containing string) {
	t.Helper()
	for _, issue := range issues {
		if issue.Severity == validate.Error && strings.Contains(issue.Message, containing) {
			return
		}
	}
	var msgs []string
	for _, i := range issues {
		msgs = append(msgs, i.String())
	}
	t.Errorf("expected error containing %q; got issues:\n%s", containing, strings.Join(msgs, "\n"))
}

func assertWarning(t *testing.T, issues validate.Issues, containing string) {
	t.Helper()
	for _, issue := range issues {
		if issue.Severity == validate.Warning && strings.Contains(issue.Message, containing) {
			return
		}
	}
	var msgs []string
	for _, i := range issues {
		msgs = append(msgs, i.String())
	}
	t.Errorf("expected warning containing %q; got issues:\n%s", containing, strings.Join(msgs, "\n"))
}

func assertNoErrors(t *testing.T, issues validate.Issues) {
	t.Helper()
	for _, issue := range issues {
		if issue.Severity == validate.Error {
			t.Errorf("unexpected error: %s", issue)
		}
	}
}

// TestV2Specs verifies that all seven v2.0.0 specs produce zero errors.
// Warnings from placeholder registries are expected and acceptable.
func TestV2Specs(t *testing.T) {
	root := repoRoot(t)
	intents := []string{
		"fetch_url", "read_file", "grep_files", "list_directory",
		"remove_files", "commit_changes", "write_file",
	}
	for _, intent := range intents {
		t.Run(intent, func(t *testing.T) {
			path := filepath.Join(root, "specs", "cli", intent, "v2.0.0.yaml")
			issues := validateFile(t, path)
			assertNoErrors(t, issues)
		})
	}
}

// Fixture tests: each broken fixture should produce specific expected errors.

func TestFixture_MissingLKIVersion(t *testing.T) {
	issues := validateFile(t, testdataPath(t, "missing_lki_version.yaml"))
	// Parser returns ErrUnsupportedFormatVersion for missing lki_version
	if len(issues) == 0 {
		t.Fatal("expected errors for missing lki_version, got none")
	}
	// Should have an error (either from parser or from validator)
	if !issues.HasErrors() {
		t.Errorf("expected errors; got only warnings: %v", issues)
	}
}

func TestFixture_MissingIntent(t *testing.T) {
	issues := validateFile(t, testdataPath(t, "missing_intent.yaml"))
	assertError(t, issues, "spec.intent")
}

func TestFixture_BadIntentVersion(t *testing.T) {
	issues := validateFile(t, testdataPath(t, "bad_intent_version.yaml"))
	assertError(t, issues, "intent_version")
}

func TestFixture_MissingBehavior(t *testing.T) {
	issues := validateFile(t, testdataPath(t, "missing_behavior.yaml"))
	assertError(t, issues, "spec.behavior")
}

func TestFixture_MissingOutputType(t *testing.T) {
	issues := validateFile(t, testdataPath(t, "missing_output_type.yaml"))
	assertError(t, issues, "output.type")
}

func TestFixture_BadTypeSyntax(t *testing.T) {
	issues := validateFile(t, testdataPath(t, "bad_type_syntax.yaml"))
	assertError(t, issues, "version suffix")
}

func TestFixture_CapabilityMissingPurpose(t *testing.T) {
	issues := validateFile(t, testdataPath(t, "capability_missing_purpose.yaml"))
	assertError(t, issues, "purpose is required")
}

func TestFixture_BadCapabilityDirection(t *testing.T) {
	issues := validateFile(t, testdataPath(t, "bad_capability_direction.yaml"))
	assertError(t, issues, "direction")
}

func TestFixture_RecursiveWithoutSafety(t *testing.T) {
	issues := validateFile(t, testdataPath(t, "recursive_without_safety.yaml"))
	assertError(t, issues, "recursion_safety is required")
}

func TestFixture_TemplateUndeclaredParam(t *testing.T) {
	issues := validateFile(t, testdataPath(t, "template_undeclared_param.yaml"))
	assertError(t, issues, "undeclared_output")
}

func TestFixture_ExampleUndeclaredParam(t *testing.T) {
	issues := validateFile(t, testdataPath(t, "example_undeclared_param.yaml"))
	assertError(t, issues, "nonexistent_param")
}

func TestFixture_ConstraintUndeclaredParam(t *testing.T) {
	issues := validateFile(t, testdataPath(t, "constraint_undeclared_param.yaml"))
	assertError(t, issues, "nonexistent_param")
}

func TestFixture_BadStateMutation(t *testing.T) {
	issues := validateFile(t, testdataPath(t, "bad_state_mutation.yaml"))
	assertError(t, issues, "visibility is required")
	assertError(t, issues, "durability is required")
	assertError(t, issues, "reversibility is required")
}

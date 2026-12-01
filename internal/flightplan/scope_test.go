package flightplan_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/playgroundlogic/lki/internal/flightplan"
)

// Tests for #10 (scope.mode read_only) and #15 (relative workspace paths
// and the --workspace override).

func readFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(testdataDir(t), name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func compileSource(t *testing.T, src string) (*flightplan.CastPlan, error) {
	t.Helper()
	fp, err := flightplan.ParseBytes([]byte(src), "inline.yaml")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return flightplan.Compile(fp, flightplan.CompileConfig{SpecsDir: specsDir(t), CompilerVersion: "test"})
}

func validateSource(t *testing.T, src string) error {
	t.Helper()
	fp, err := flightplan.ParseBytes([]byte(src), "inline.yaml")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return flightplan.Validate(fp)
}

func TestLoadFile_ResolvesRelativeWorkspace(t *testing.T) {
	dir := t.TempDir()
	src := strings.Replace(readFixture(t, "example1_json_to_yaml.yaml"),
		"workspace: /home/scott/src/configs-demo", "workspace: ./ws", 1)
	src = strings.Replace(src, "repo: /home/scott/src/configs-demo", "repo: ws", 1)
	if !strings.Contains(src, "workspace: ./ws") || !strings.Contains(src, "repo: ws") {
		t.Fatal("fixture no longer has the expected workspace lines")
	}
	path := filepath.Join(dir, "plan.yaml")
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	fp, err := flightplan.LoadFile(path)
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	want := filepath.Join(dir, "ws")
	if fp.Scope.Workspace != want {
		t.Errorf("workspace = %q, want %q", fp.Scope.Workspace, want)
	}
	if fp.Scope.Git.Repo != want {
		t.Errorf("git.repo = %q, want %q", fp.Scope.Git.Repo, want)
	}
	if err := flightplan.Validate(fp); err != nil {
		if ve, ok := err.(*flightplan.ValidationError); !ok || ve.HasErrors() {
			t.Errorf("resolved plan should validate: %v", err)
		}
	}
}

func TestValidate_RelativeWorkspaceWithoutFile(t *testing.T) {
	src := strings.Replace(readFixture(t, "example2_readonly.yaml"),
		"workspace: /home/alice/src/backend", "workspace: src/backend", 1)
	fp, err := flightplan.ParseBytes([]byte(src), "inline.yaml")
	if err != nil {
		t.Fatal(err)
	}
	assertValidationError(t, flightplan.Validate(fp), "is relative")
}

func TestOverrideWorkspace(t *testing.T) {
	dir := t.TempDir()
	fp := &flightplan.FlightPlan{Scope: flightplan.Scope{
		Workspace: "/tmp/old",
		Git:       &flightplan.GitScope{Repo: "/tmp/old"},
	}}
	if err := fp.OverrideWorkspace(dir); err != nil {
		t.Fatal(err)
	}
	if fp.Scope.Workspace != dir || fp.Scope.Git.Repo != dir {
		t.Errorf("workspace=%q repo=%q, want both %q", fp.Scope.Workspace, fp.Scope.Git.Repo, dir)
	}

	// A repository elsewhere stays where it is.
	fp = &flightplan.FlightPlan{Scope: flightplan.Scope{
		Workspace: "/tmp/old",
		Git:       &flightplan.GitScope{Repo: "/srv/repo"},
	}}
	if err := fp.OverrideWorkspace(dir); err != nil {
		t.Fatal(err)
	}
	if fp.Scope.Git.Repo != "/srv/repo" {
		t.Errorf("unrelated repo moved to %q", fp.Scope.Git.Repo)
	}

	// A relative override is made absolute.
	fp = &flightplan.FlightPlan{}
	if err := fp.OverrideWorkspace("rel"); err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(fp.Scope.Workspace) {
		t.Errorf("override not absolute: %q", fp.Scope.Workspace)
	}
}

func TestReadOnly_ExcludesWritingIntents(t *testing.T) {
	src := readFixture(t, "example2_readonly.yaml")
	if !strings.Contains(src, "mode: read_only") {
		t.Fatal("example2 fixture no longer declares mode: read_only")
	}
	plan, err := compileSource(t, src)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	for _, in := range []string{"read_file", "grep_files", "list_directory"} {
		assertIntentAllowed(t, plan, in)
	}
	for _, in := range []string{"write_file", "remove_files", "commit_changes"} {
		assertIntentOmitted(t, plan, in)
	}
	for _, r := range plan.OmittedIntents {
		if r.Intent == "write_file" && !strings.Contains(r.ReasonOmitted, "read_only") {
			t.Errorf("write_file omission reason = %q", r.ReasonOmitted)
		}
	}
	for _, a := range []string{`"Filesystem::Write"`, `"Filesystem::Delete"`, `"Filesystem::Execute"`} {
		if !strings.Contains(plan.CedarPolicies.TenantTemplate, a) {
			t.Errorf("tenant template lacks read_only forbid for %s:\n%s", a, plan.CedarPolicies.TenantTemplate)
		}
	}
}

func TestReadWrite_IsDefault(t *testing.T) {
	src := strings.Replace(readFixture(t, "example2_readonly.yaml"),
		"mode: read_only", "mode: read_write", 1)
	plan, err := compileSource(t, src)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	assertIntentAllowed(t, plan, "write_file")
	if strings.Contains(plan.CedarPolicies.TenantTemplate, "scope.mode read_only") {
		t.Error("read_write plan got the read_only forbid")
	}
}

func TestReadOnly_WithGitIsInvalid(t *testing.T) {
	src := strings.Replace(readFixture(t, "example1_json_to_yaml.yaml"),
		"  network: deny\n", "  mode: read_only\n  network: deny\n", 1)
	assertValidationError(t, validateSource(t, src), "read_only cast can't declare scope.git")
}

func TestMode_UnknownIsInvalid(t *testing.T) {
	src := strings.Replace(readFixture(t, "example2_readonly.yaml"),
		"mode: read_only", "mode: append_only", 1)
	assertValidationError(t, validateSource(t, src), `got "append_only"`)
}

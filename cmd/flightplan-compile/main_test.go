package main

import (
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	_, thisFile, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(thisFile), "..", "..")
}

func testdataPath(t *testing.T, name string) string {
	t.Helper()
	return filepath.Join(filepath.Dir(repoRoot(t)), "lki", "cmd", "flightplan-compile", "testdata", name)
}

// runCompiler builds and runs the flightplan-compile binary against a fixture.
// extraArgs are prepended before the plan path (they must be flags, not positional args).
func runCompiler(t *testing.T, fixture string, extraArgs ...string) (stdout, stderr string, exitCode int) {
	t.Helper()
	root := repoRoot(t)
	planPath := filepath.Join(root, "cmd", "flightplan-compile", "testdata", fixture)
	specsDir := filepath.Join(root, "specs", "cli")

	args := []string{"run", "./cmd/flightplan-compile/",
		"--specs-dir=" + specsDir,
	}
	args = append(args, extraArgs...)
	args = append(args, planPath)

	cmd := exec.Command("go", args...)
	cmd.Dir = root

	var outBuf, errBuf strings.Builder
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf

	err := cmd.Run()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		} else {
			t.Fatalf("run compiler: %v", err)
		}
	}
	return outBuf.String(), errBuf.String(), exitCode
}

func TestCLI_Example1_ExitsZero(t *testing.T) {
	stdout, stderr, code := runCompiler(t, "example1_json_to_yaml.yaml")
	if code != 0 {
		t.Errorf("exit code: got %d, want 0\nstderr: %s", code, stderr)
	}
	if !strings.Contains(stdout, "cast_plan_version") {
		t.Errorf("stdout missing cast_plan_version:\n%s", stdout[:min(len(stdout), 200)])
	}
	if !strings.Contains(stderr, "6 intent(s) allowed") {
		t.Errorf("stderr missing intent count: %q", stderr)
	}
}

func TestCLI_Example2_ExitsZero(t *testing.T) {
	stdout, stderr, code := runCompiler(t, "example2_readonly.yaml")
	if code != 0 {
		t.Errorf("exit code: got %d, want 0\nstderr: %s", code, stderr)
	}
	if !strings.Contains(stdout, "cast_plan_version") {
		t.Errorf("stdout missing cast_plan_version")
	}
	// Example 2: read_only workspace, no git, no network
	// → 3 allowed (read_file, grep_files, list_directory), 4 omitted
	if !strings.Contains(stderr, "3 intent(s) allowed") {
		t.Errorf("stderr missing intent count: %q", stderr)
	}
}

func TestCLI_Example3_ExitsZero(t *testing.T) {
	stdout, stderr, code := runCompiler(t, "example3_network.yaml")
	if code != 0 {
		t.Errorf("exit code: got %d, want 0\nstderr: %s", code, stderr)
	}
	// 6 allowed (all fs specs + fetch_url), 1 omitted (commit_changes)
	if !strings.Contains(stderr, "6 intent(s) allowed") {
		t.Errorf("stderr: %q", stderr)
	}
	if !strings.Contains(stdout, "api.example.com") {
		t.Errorf("stdout missing api.example.com in tenant template:\n%s", stdout[:min(len(stdout), 500)])
	}
}

func TestCLI_JSONFormat(t *testing.T) {
	stdout, _, code := runCompiler(t, "example1_json_to_yaml.yaml", "--format=json")
	if code != 0 {
		t.Errorf("exit code: got %d, want 0", code)
	}
	if !strings.Contains(stdout, `"cast_plan_version"`) {
		t.Errorf("JSON output missing cast_plan_version: %s", stdout[:min(len(stdout), 200)])
	}
}

func TestCLI_BadVersion_ExitsOne(t *testing.T) {
	_, _, code := runCompiler(t, "bad_unsupported_version.yaml")
	if code != 1 {
		t.Errorf("exit code: got %d, want 1", code)
	}
}

func TestCLI_BadDuration_ExitsOne(t *testing.T) {
	_, _, code := runCompiler(t, "bad_bad_duration.yaml")
	if code != 1 {
		t.Errorf("exit code: got %d, want 1", code)
	}
}

func TestCLI_MissingQuarry_ExitsOne(t *testing.T) {
	_, _, code := runCompiler(t, "bad_missing_quarry.yaml")
	if code != 1 {
		t.Errorf("exit code: got %d, want 1", code)
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func TestCLI_WorkspaceOverride(t *testing.T) {
	ws := filepath.Join(t.TempDir(), "demo ws")
	stdout, stderr, code := runCompiler(t, "example1_json_to_yaml.yaml", "--workspace="+ws)
	if code != 0 {
		t.Fatalf("exit code: got %d, want 0\nstderr: %s", code, stderr)
	}
	if !strings.Contains(stdout, ws) {
		t.Errorf("compiled plan does not mention the override workspace %q", ws)
	}
	if strings.Contains(stdout, "/home/scott/src/configs-demo") {
		t.Error("compiled plan still names the fixture workspace")
	}
	if !strings.Contains(stdout, "workspace_override:") {
		t.Error("compiled_from does not record the workspace override")
	}
}

func TestCLI_WarningsPrintedAndStrictFails(t *testing.T) {
	_, stderr, code := runCompiler(t, "warn_tokens_unlimited.yaml")
	if code != 0 {
		t.Fatalf("non-strict exit code: got %d, want 0\nstderr: %s", code, stderr)
	}
	if !strings.Contains(stderr, "warning [budget.tokens]") {
		t.Errorf("stderr lacks the budget.tokens warning:\n%s", stderr)
	}
	_, stderr, code = runCompiler(t, "warn_tokens_unlimited.yaml", "--strict")
	if code == 0 {
		t.Fatalf("--strict exit code: got 0, want non-zero\nstderr: %s", stderr)
	}
	if !strings.Contains(stderr, "budget.tokens") {
		t.Errorf("--strict stderr does not name the warning:\n%s", stderr)
	}
}

func TestCLI_GitPushWithoutPermitFails(t *testing.T) {
	_, stderr, code := runCompiler(t, "bad_git_push_no_permit.yaml")
	if code == 0 {
		t.Fatalf("exit code: got 0, want non-zero")
	}
	if !strings.Contains(stderr, "scope.git.push") {
		t.Errorf("stderr does not name scope.git.push:\n%s", stderr)
	}
}

func TestCLI_GuardPlan(t *testing.T) {
	stdout, stderr, code := runCompiler(t, "guard_workspace.yaml", "--guard")
	if code != 0 {
		t.Fatalf("--guard exit code %d\nstderr: %s", code, stderr)
	}
	if !strings.Contains(stdout, "mode: guard") || strings.Contains(stdout, "quarry: |") {
		t.Errorf("guard plan output lacks mode: guard or carries a quarry:\n%s", stdout[:min(len(stdout), 400)])
	}
	if _, stderr, code = runCompiler(t, "guard_workspace.yaml"); code == 0 || !strings.Contains(stderr, "quarry is required") {
		t.Errorf("compiling a guard plan as a cast: code=%d stderr=%s", code, stderr)
	}
	if _, stderr, code = runCompiler(t, "example1_json_to_yaml.yaml", "--guard"); code == 0 || !strings.Contains(stderr, "a guard plan has no quarry") {
		t.Errorf("compiling a cast plan with --guard: code=%d stderr=%s", code, stderr)
	}
}

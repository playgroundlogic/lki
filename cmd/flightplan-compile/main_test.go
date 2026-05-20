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
	// Example 2: workspace grants all fs ops, no git, no network
	// → 5 allowed (read/write/delete specs), 2 omitted (commit_changes, fetch_url)
	if !strings.Contains(stderr, "5 intent(s) allowed") {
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

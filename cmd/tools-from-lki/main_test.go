package main

import (
	"encoding/json"
	"os"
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

func runTool(t *testing.T, args ...string) (stdout, stderr string, exitCode int) {
	t.Helper()
	root := repoRoot(t)
	fullArgs := append([]string{"run", "./cmd/tools-from-lki/"}, args...)
	cmd := exec.Command("go", fullArgs...)
	cmd.Dir = root
	var outBuf, errBuf strings.Builder
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			exitCode = ee.ExitCode()
		} else {
			t.Fatalf("run: %v", err)
		}
	}
	return outBuf.String(), errBuf.String(), exitCode
}

// compileCastPlan compiles a flight plan fixture to a temp cast plan file.
func compileCastPlan(t *testing.T, fixture string) string {
	t.Helper()
	root := repoRoot(t)
	out := filepath.Join(t.TempDir(), "cast.yaml")
	args := []string{
		"run", "./cmd/flightplan-compile/",
		"--specs-dir=" + filepath.Join(root, "specs", "cli"),
		"--output=" + out,
		filepath.Join(root, "cmd", "flightplan-compile", "testdata", fixture),
	}
	cmd := exec.Command("go", args...)
	cmd.Dir = root
	if err := cmd.Run(); err != nil {
		t.Fatalf("compile cast plan: %v", err)
	}
	return out
}

func TestSpecsDir_SevenTools(t *testing.T) {
	root := repoRoot(t)
	stdout, stderr, code := runTool(t,
		"--specs-dir="+filepath.Join(root, "specs", "cli"),
		"--count",
	)
	if code != 0 {
		t.Fatalf("exit code %d\nstderr: %s", code, stderr)
	}
	if !strings.Contains(stderr, "7 tool definition(s)") {
		t.Errorf("stderr missing count: %q", stderr)
	}

	// Parse output as JSON
	var tools []map[string]any
	if err := json.Unmarshal([]byte(stdout), &tools); err != nil {
		t.Fatalf("JSON parse: %v\noutput: %s", err, stdout[:min(len(stdout), 500)])
	}
	if len(tools) != 7 {
		t.Errorf("JSON tool count: got %d, want 7", len(tools))
	}

	// Verify each tool has name, description, input_schema
	for _, tool := range tools {
		if tool["name"] == nil || tool["name"] == "" {
			t.Error("tool missing name")
		}
		if tool["description"] == nil || tool["description"] == "" {
			t.Error("tool missing description")
		}
		schema, ok := tool["input_schema"].(map[string]any)
		if !ok || schema == nil {
			t.Errorf("tool %v: input_schema is not an object", tool["name"])
		}
	}
}

func TestSpecsDir_FetchURLTool(t *testing.T) {
	root := repoRoot(t)
	stdout, _, code := runTool(t,
		"--specs-dir="+filepath.Join(root, "specs", "cli"),
		"--pretty",
	)
	if code != 0 {
		t.Fatalf("exit code %d", code)
	}

	var tools []map[string]any
	if err := json.Unmarshal([]byte(stdout), &tools); err != nil {
		t.Fatalf("JSON parse: %v", err)
	}

	// Find fetch_url
	var fetchURL map[string]any
	for _, tool := range tools {
		if tool["name"] == "fetch_url" {
			fetchURL = tool
			break
		}
	}
	if fetchURL == nil {
		t.Fatal("fetch_url tool not found")
	}

	// Description should mention HTTP
	desc := fetchURL["description"].(string)
	if !strings.Contains(desc, "HTTP") {
		t.Error("fetch_url description missing HTTP")
	}

	// Input schema has url parameter
	schema := fetchURL["input_schema"].(map[string]any)
	props := schema["properties"].(map[string]any)
	if _, ok := props["url"]; !ok {
		t.Error("fetch_url schema missing url parameter")
	}

	// timeout has Duration pattern
	timeout := props["timeout"].(map[string]any)
	if timeout["pattern"] == nil {
		t.Error("timeout missing pattern")
	}
}

func TestCastPlan_AllowedIntentsOnly(t *testing.T) {
	root := repoRoot(t)
	// Example 1: workspace + git, no network → 6 allowed (all except fetch_url)
	castPath := compileCastPlan(t, "example1_json_to_yaml.yaml")

	stdout, stderr, code := runTool(t,
		"--cast-plan="+castPath,
		"--specs-base="+filepath.Join(root, "specs", "cli"),
		"--count",
	)
	if code != 0 {
		t.Fatalf("exit code %d\nstderr: %s", code, stderr)
	}
	if !strings.Contains(stderr, "6 tool definition(s)") {
		t.Errorf("stderr: %q (expected 6 tool definitions)", stderr)
	}

	var tools []map[string]any
	if err := json.Unmarshal([]byte(stdout), &tools); err != nil {
		t.Fatalf("JSON parse: %v", err)
	}
	if len(tools) != 6 {
		t.Errorf("tool count: got %d, want 6", len(tools))
	}

	// fetch_url must NOT be included
	for _, tool := range tools {
		if tool["name"] == "fetch_url" {
			t.Error("fetch_url should be excluded from example1 cast plan (no network scope)")
		}
	}

	// commit_changes must be included
	found := false
	for _, tool := range tools {
		if tool["name"] == "commit_changes" {
			found = true
		}
	}
	if !found {
		t.Error("commit_changes must be included in example1 cast plan (git scope declared)")
	}
}

func TestCastPlan_NetworkExampleIncludesFetchURL(t *testing.T) {
	root := repoRoot(t)
	// Example 3: workspace + network to api.example.com → 6 allowed including fetch_url
	castPath := compileCastPlan(t, "example3_network.yaml")

	stdout, _, code := runTool(t,
		"--cast-plan="+castPath,
		"--specs-base="+filepath.Join(root, "specs", "cli"),
	)
	if code != 0 {
		t.Fatalf("exit code %d", code)
	}

	var tools []map[string]any
	if err := json.Unmarshal([]byte(stdout), &tools); err != nil {
		t.Fatalf("JSON parse: %v", err)
	}

	found := false
	for _, tool := range tools {
		if tool["name"] == "fetch_url" {
			found = true
		}
	}
	if !found {
		t.Error("fetch_url should be included in example3 cast plan (network permitted)")
	}
}

func TestUsageError_NoMode(t *testing.T) {
	_, _, code := runTool(t) // no flags
	if code == 0 {
		t.Error("expected non-zero exit for usage error, got 0")
	}
}

func TestUsageError_BothModes(t *testing.T) {
	root := repoRoot(t)
	_, _, code := runTool(t,
		"--specs-dir="+filepath.Join(root, "specs", "cli"),
		"--cast-plan=/dev/null",
	)
	if code == 0 {
		t.Error("expected non-zero exit for usage error, got 0")
	}
}

func TestPrettyFlag(t *testing.T) {
	root := repoRoot(t)
	pretty, _, _ := runTool(t, "--specs-dir="+filepath.Join(root, "specs", "cli"), "--pretty")
	compact, _, _ := runTool(t, "--specs-dir="+filepath.Join(root, "specs", "cli"))

	if !strings.Contains(pretty, "\n") {
		t.Error("--pretty output should contain newlines")
	}

	// Both should parse to the same tools
	var prettyTools, compactTools []map[string]any
	json.Unmarshal([]byte(pretty), &prettyTools)
	json.Unmarshal([]byte(compact), &compactTools)
	if len(prettyTools) != len(compactTools) {
		t.Errorf("pretty=%d compact=%d tools", len(prettyTools), len(compactTools))
	}
}

// TestOutputSorted verifies tool names are sorted alphabetically.
func TestOutputSorted(t *testing.T) {
	root := repoRoot(t)
	stdout, _, code := runTool(t, "--specs-dir="+filepath.Join(root, "specs", "cli"))
	if code != 0 {
		t.Fatalf("exit code %d", code)
	}
	var tools []map[string]any
	json.Unmarshal([]byte(stdout), &tools)

	names := make([]string, len(tools))
	for i, tool := range tools {
		names[i] = tool["name"].(string)
	}
	for i := 1; i < len(names); i++ {
		if names[i] < names[i-1] {
			t.Errorf("tools not sorted: %q before %q", names[i-1], names[i])
		}
	}
}

func TestTempDirSetup(t *testing.T) {
	dir := t.TempDir()
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("TempDir: %v", err)
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

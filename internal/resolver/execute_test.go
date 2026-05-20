package resolver_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/playgroundlogic/lki/internal/resolver"
)

func TestExecute_SimpleCommand(t *testing.T) {
	dir := t.TempDir()
	// Write a test file
	testFile := filepath.Join(dir, "test.txt")
	os.WriteFile(testFile, []byte("hello world\n"), 0644)

	cmd := &resolver.ResolvedCommand{
		Args:       []string{"cat", testFile},
		WorkingDir: dir,
		Env:        resolver.DefaultEnv,
	}

	result := resolver.Execute(context.Background(), cmd, 10*time.Second)
	if !result.Success() {
		t.Errorf("expected success, got exit=%d err=%v stderr=%s", result.ExitCode, result.Error, result.Stderr)
	}
	if !strings.Contains(string(result.Stdout), "hello world") {
		t.Errorf("stdout missing content: %q", result.Stdout)
	}
}

func TestExecute_NonZeroExit(t *testing.T) {
	cmd := &resolver.ResolvedCommand{
		Args:       []string{"cat", "/nonexistent/path/that/does/not/exist"},
		WorkingDir: os.TempDir(),
		Env:        resolver.DefaultEnv,
	}

	result := resolver.Execute(context.Background(), cmd, 10*time.Second)
	if result.Success() {
		t.Error("expected failure for nonexistent file")
	}
	if result.ExitCode == 0 {
		t.Error("expected non-zero exit code")
	}
	// Error field should be nil (command ran, just failed)
	if result.Error != nil {
		t.Errorf("Error should be nil for exit-code failure, got: %v", result.Error)
	}
}

func TestExecute_Timeout(t *testing.T) {
	cmd := &resolver.ResolvedCommand{
		Args:       []string{"sleep", "10"},
		WorkingDir: os.TempDir(),
		Env:        resolver.DefaultEnv,
	}

	result := resolver.Execute(context.Background(), cmd, 50*time.Millisecond)
	if !result.Timeout {
		t.Error("expected timeout")
	}
	if result.ExitCode != -1 {
		t.Errorf("expected exit code -1 for timeout, got %d", result.ExitCode)
	}
}

func TestExecute_WorkingDirectory(t *testing.T) {
	dir := t.TempDir()
	cmd := &resolver.ResolvedCommand{
		Args:       []string{"pwd"},
		WorkingDir: dir,
		Env:        resolver.DefaultEnv,
	}

	result := resolver.Execute(context.Background(), cmd, 10*time.Second)
	if !result.Success() {
		t.Fatalf("pwd failed: %v", result.Error)
	}
	// Stdout should contain the working directory (may have /private prefix on macOS)
	stdout := strings.TrimSpace(string(result.Stdout))
	if !strings.HasSuffix(stdout, filepath.Base(dir)) {
		t.Errorf("pwd output %q doesn't match working dir %q", stdout, dir)
	}
}

func TestExecute_EnvironmentScrub(t *testing.T) {
	// Set a custom env var in the parent process
	os.Setenv("LKI_TEST_SECRET", "should-not-appear")
	defer os.Unsetenv("LKI_TEST_SECRET")

	cmd := &resolver.ResolvedCommand{
		Args:       []string{"sh", "-c", "echo $LKI_TEST_SECRET"},
		WorkingDir: os.TempDir(),
		Env:        resolver.DefaultEnv, // deliberately minimal
	}

	result := resolver.Execute(context.Background(), cmd, 10*time.Second)
	if !result.Success() {
		t.Fatalf("command failed: %v", result.Error)
	}
	// The secret should NOT appear in the subprocess output
	if strings.Contains(string(result.Stdout), "should-not-appear") {
		t.Error("env var LKI_TEST_SECRET leaked into subprocess environment")
	}
}

func TestExecute_StderrCapture(t *testing.T) {
	cmd := &resolver.ResolvedCommand{
		Args:       []string{"sh", "-c", "echo 'error message' >&2; exit 1"},
		WorkingDir: os.TempDir(),
		Env:        resolver.DefaultEnv,
	}

	result := resolver.Execute(context.Background(), cmd, 10*time.Second)
	if result.Success() {
		t.Error("expected failure")
	}
	if !strings.Contains(string(result.Stderr), "error message") {
		t.Errorf("stderr missing error message: %q", result.Stderr)
	}
}

func TestExecute_DurationRecorded(t *testing.T) {
	cmd := &resolver.ResolvedCommand{
		Args:       []string{"echo", "fast"},
		WorkingDir: os.TempDir(),
		Env:        resolver.DefaultEnv,
	}

	result := resolver.Execute(context.Background(), cmd, 10*time.Second)
	if result.DurationMS < 0 {
		t.Errorf("DurationMS is negative: %d", result.DurationMS)
	}
	if result.StartedAt.IsZero() {
		t.Error("StartedAt is zero")
	}
	if result.CompletedAt.IsZero() {
		t.Error("CompletedAt is zero")
	}
	if !result.CompletedAt.After(result.StartedAt) {
		t.Error("CompletedAt is not after StartedAt")
	}
}

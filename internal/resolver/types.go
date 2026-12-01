package resolver

import (
	"time"

	"github.com/playgroundlogic/lki/internal/spec"
)

// ResolvedCommand is the fully-constructed command ready for execution.
type ResolvedCommand struct {
	// Args is the command argv (index 0 is the executable).
	// When IsShell is true, this begins with ["sh", "-c", <shell_string>]
	// and may include an argument zero followed by bound parameter values.
	Args []string
	// IsShell is true when the command requires shell execution.
	// Set when the template contains shell metacharacters.
	IsShell bool
	// WorkingDir is the directory the command should run in.
	WorkingDir string
	// Env is the explicit environment for the subprocess.
	// Replaces (not augments) the parent environment.
	Env []string
	// SelectedImpl is the chosen implementation entry (for diagnostics).
	SelectedImpl *spec.Implementation
	// ToolName is the name of the selected tool.
	ToolName string
	// ToolVersion is the version string found by probeToolVersion (may be empty).
	ToolVersion string
	// ExecPath is the resolved path to the executable.
	ExecPath string
	// Sandboxed is true when the command runs under the execution
	// sandbox (sandbox.go); SandboxNote records any gap in it.
	Sandboxed   bool
	SandboxNote string
}

// ExecutionResult is the outcome of running a ResolvedCommand.
type ExecutionResult struct {
	// ExitCode is the process exit code.
	ExitCode int
	// Stdout is the captured stdout (capped at MaxOutputBytes).
	Stdout []byte
	// Stderr is the captured stderr (capped at MaxOutputBytes).
	Stderr []byte
	// DurationMS is the wall-clock execution time in milliseconds.
	DurationMS int64
	// StartedAt and CompletedAt are wall-clock timestamps.
	StartedAt   time.Time
	CompletedAt time.Time
	// Timeout is true if the command was killed due to timeout.
	Timeout bool
	// Error is a non-nil execution-level error (distinct from non-zero ExitCode).
	// ExitCode != 0 is a command failure; Error != nil is a resolver failure
	// (e.g., the process couldn't be spawned at all).
	Error error
}

// Success returns true when the command completed with exit code 0.
func (r ExecutionResult) Success() bool {
	return r.Error == nil && r.ExitCode == 0 && !r.Timeout
}

// MaxOutputBytes caps stdout/stderr capture to avoid memory exhaustion.
const MaxOutputBytes = 4 * 1024 * 1024 // 4MB

// ValidationResult is the outcome of parameter validation.
type ValidationResult struct {
	// Valid is true when all validation passed.
	Valid bool
	// Errors are per-parameter validation failures.
	Errors []ValidationError
}

// ValidationError describes one parameter validation failure.
type ValidationError struct {
	Parameter string
	Message   string
}

func (v ValidationResult) Error() string {
	if v.Valid {
		return ""
	}
	s := "parameter validation failed:"
	for _, e := range v.Errors {
		s += "\n  " + e.Parameter + ": " + e.Message
	}
	return s
}

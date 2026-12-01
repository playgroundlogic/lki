package resolver

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/playgroundlogic/lki/internal/intentstub"
	"github.com/playgroundlogic/lki/internal/spec"
)

// Resolver is a real IntentExecutor that runs the Chapter 11 pipeline.
// It replaces Session 3's StubExecutor for production use.
//
// The pipeline stages implemented here (following Chapter 11):
//  1. Parameter validation (validate.go)
//  2. Resolver constraints (validate.go)
//  3. Cross-parameter constraints (skipped; F-042 gap)
//     4-7. PDP evaluation (done by internal/cast before calling us)
//  8. Implementation selection (selection.go)
//  9. Template substitution (interpolate.go + construct.go)
//  10. Execution (execute.go)
//  11. Audit emission (done by internal/cast after we return)
type Resolver struct {
	// SpecsDir is the directory containing LKI specs.
	SpecsDir string
	// WorkspaceDir is the root workspace directory for the cast.
	// Used as the default working directory and for environment setup.
	WorkspaceDir string
	// Timeout is the per-stoop execution timeout. Default: DefaultTimeout.
	Timeout time.Duration
	// Sandbox selects execution sandboxing (sandbox.go). Empty means
	// DefaultSandboxMode(), which reads LKI_SANDBOX and defaults to auto.
	Sandbox SandboxMode
	// specs is the loaded spec cache (populated on first use).
	specs map[string]*spec.Spec
}

// NewResolver creates a Resolver for the given specs directory and workspace.
func NewResolver(specsDir, workspaceDir string) *Resolver {
	return &Resolver{
		SpecsDir:     specsDir,
		WorkspaceDir: workspaceDir,
		Timeout:      DefaultTimeout,
	}
}

// Execute runs the resolver pipeline for one intent invocation.
// Implements intentstub.IntentExecutor.
func (r *Resolver) Execute(intentName string, params map[string]any) intentstub.Result {
	start := time.Now()

	result, err := r.execute(intentName, params)
	if err != nil {
		return intentstub.Result{
			Error:      err,
			DurationMS: time.Since(start).Milliseconds(),
		}
	}
	return result
}

// execute is the internal implementation with proper error propagation.
func (r *Resolver) execute(intentName string, params map[string]any) (intentstub.Result, error) {
	// Ensure specs are loaded
	if err := r.ensureSpecsLoaded(); err != nil {
		return intentstub.Result{}, fmt.Errorf("load specs: %w", err)
	}

	s, ok := r.specs[intentName]
	if !ok {
		return intentstub.Result{}, fmt.Errorf("unknown intent: %s", intentName)
	}

	// Stage 1+2: Parameter validation and resolver constraints
	// Make a copy of params so defaults are applied without mutating the caller's map
	paramsCopy := make(map[string]any, len(params))
	for k, v := range params {
		paramsCopy[k] = v
	}

	validation := validateParameters(s, paramsCopy, r.WorkspaceDir)
	if !validation.Valid {
		return intentstub.Result{
			Error: fmt.Errorf("constraint_violation: %s", validation.Error()),
		}, nil
	}

	// Stage 8: Implementation selection
	sel, err := SelectImplementation(s, paramsCopy)
	if err != nil {
		return intentstub.Result{
			Error: fmt.Errorf("no_implementation_available: %w", err),
		}, nil
	}

	// Stage 9: Template substitution + command construction
	cmd, err := BuildCommand(s, sel.Impl, paramsCopy, r.WorkspaceDir, sel.ToolPath)
	if err != nil {
		return intentstub.Result{
			Error: fmt.Errorf("template_substitution: %w", err),
		}, nil
	}
	cmd.ToolVersion = sel.ToolVersion

	// Execution sandbox (F-051)
	cmd, cleanup, err := r.sandbox(s, cmd)
	if err != nil {
		return intentstub.Result{Error: err}, nil
	}
	defer cleanup()

	// Stage 10: Execution
	timeout := r.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	execResult := Execute(context.Background(), cmd, timeout)

	// Map ExecutionResult → intentstub.Result
	output := buildOutput(intentName, paramsCopy, execResult)

	result := intentstub.Result{
		Output:     output,
		DurationMS: execResult.DurationMS,
	}

	if execResult.Timeout {
		result.Error = fmt.Errorf("timeout: command timed out after %v", timeout)
	} else if execResult.Error != nil {
		result.Error = execResult.Error
	} else if execResult.ExitCode != 0 {
		result.Error = fmt.Errorf("command failed: exit code %d\nstderr: %s",
			execResult.ExitCode, truncate(string(execResult.Stderr), 512))
	}

	return result, nil
}

// ensureSpecsLoaded loads specs from SpecsDir on first call.
func (r *Resolver) ensureSpecsLoaded() error {
	if r.specs != nil {
		return nil
	}
	// Without pinned specs (SetSpecs), run the latest format-0.2 specs.
	catalog, err := spec.LoadCatalog(r.SpecsDir)
	if err != nil {
		return err
	}
	r.specs = catalog.Latest("0.2")
	return nil
}

// SetSpecs fixes the specs the resolver executes, keyed by intent; the
// cast passes the versions its plan pins.
func (r *Resolver) SetSpecs(specs map[string]*spec.Spec) { r.specs = specs }

// buildOutput constructs the structured output for an intent invocation.
// Each intent has a documented output type (Chapter 10); we build a
// map[string]any that matches the spec's output schema.
func buildOutput(intentName string, params map[string]any, exec ExecutionResult) any {
	stdout := string(exec.Stdout)
	stderr := string(exec.Stderr)

	switch intentName {
	case "read_file":
		path, _ := params["path"].(string)
		return map[string]any{
			"path":    path,
			"content": stdout,
			"bytes":   int64(len(exec.Stdout)),
		}

	case "write_file":
		path, _ := params["path"].(string)
		return map[string]any{
			"path":          path,
			"bytes_written": int64(len(fmt.Sprintf("%v", params["content"]))),
			"result":        "written",
		}

	case "list_directory":
		path, _ := params["path"].(string)
		return map[string]any{
			"path":       path,
			"raw_output": stdout,
			"truncated":  false,
		}

	case "grep_files":
		return map[string]any{
			"raw_output":    stdout,
			"total_matches": countLines(stdout),
		}

	case "remove_files":
		return map[string]any{
			"result": "removed",
		}

	case "commit_changes":
		// Parse commit hash from git output
		hash := parseGitCommitHash(stdout + stderr)
		return map[string]any{
			"commit_hash":   hash,
			"short_hash":    truncate(hash, 8),
			"files_changed": countLines(stdout),
		}

	case "fetch_url":
		return map[string]any{
			"content": stdout,
			"bytes":   int64(len(exec.Stdout)),
		}

	default:
		return map[string]any{
			"intent":    intentName,
			"stdout":    stdout,
			"stderr":    stderr,
			"exit_code": exec.ExitCode,
		}
	}
}

// parseGitCommitHash extracts the commit hash from `git commit` output.
// Typical output: "[main abc1234] Commit message"
func parseGitCommitHash(output string) string {
	// Look for pattern: [branch hash]
	for _, line := range splitLines(output) {
		if len(line) > 0 && line[0] == '[' {
			// Find the hash between space and ']'
			start := len(line)
			for i, ch := range line {
				if ch == ' ' {
					start = i + 1
				}
				if ch == ']' && start < i {
					return line[start:i]
				}
			}
		}
	}
	return ""
}

func countLines(s string) int {
	if s == "" {
		return 0
	}
	n := 0
	for _, ch := range s {
		if ch == '\n' {
			n++
		}
	}
	if len(s) > 0 && s[len(s)-1] != '\n' {
		n++
	}
	return n
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	var lines []string
	start := 0
	for i, ch := range s {
		if ch == '\n' {
			lines = append(lines, s[start:i])
			start = i + 1
		}
	}
	if start < len(s) {
		lines = append(lines, s[start:])
	}
	return lines
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// sandbox wraps cmd in the execution sandbox according to r.Sandbox. The
// returned cleanup removes the stoop's private temp directory.
func (r *Resolver) sandbox(s *spec.Spec, cmd *ResolvedCommand) (*ResolvedCommand, func(), error) {
	mode := r.Sandbox
	if mode == "" {
		mode = DefaultSandboxMode()
	}
	if mode == SandboxOff {
		return cmd, func() {}, nil
	}
	tmp, err := os.MkdirTemp("", "lki-stoop-")
	if err != nil {
		return nil, nil, fmt.Errorf("sandbox: temp dir: %w", err)
	}
	cleanup := func() { _ = os.RemoveAll(tmp) }
	// The sandbox wraps an absolute executable path. Commands are built
	// with the bare name ("sh", "cat"); resolve it the way exec would.
	target, err := absoluteCommand(cmd)
	if err != nil {
		cleanup()
		return nil, nil, fmt.Errorf("sandbox: %w", err)
	}
	policy := PolicyFor(s, r.WorkspaceDir, cmd.ExecPath, tmp)
	if policy.ReadDeny != "" {
		policy.ReadAllow = append(policy.ReadAllow, realPath(target.Args[0]))
	}
	wrapped, why := sandboxCommand(target, policy)
	if wrapped == nil {
		cleanup()
		if mode == SandboxRequire {
			return nil, nil, fmt.Errorf("sandbox_unavailable: %s (LKI_SANDBOX=require)", why)
		}
		cmd.SandboxNote = "unsandboxed: " + why
		return cmd, func() {}, nil
	}
	wrapped.Env = withEnv(wrapped.Env, "TMPDIR", realPath(tmp))
	return wrapped, cleanup, nil
}

// absoluteCommand returns cmd with Args[0] resolved to an absolute path,
// using the same PATH lookup exec.Command performs at run time.
func absoluteCommand(cmd *ResolvedCommand) (*ResolvedCommand, error) {
	if len(cmd.Args) == 0 {
		return nil, fmt.Errorf("empty command")
	}
	if filepath.IsAbs(cmd.Args[0]) {
		return cmd, nil
	}
	path, err := exec.LookPath(cmd.Args[0])
	if err != nil {
		return nil, fmt.Errorf("resolve %q: %w", cmd.Args[0], err)
	}
	if !filepath.IsAbs(path) {
		if path, err = filepath.Abs(path); err != nil {
			return nil, err
		}
	}
	out := *cmd
	out.Args = append([]string{path}, cmd.Args[1:]...)
	return &out, nil
}

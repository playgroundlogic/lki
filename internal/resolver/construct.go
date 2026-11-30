package resolver

import (
	"fmt"
	"os"
	"strings"

	"github.com/playgroundlogic/lki/internal/spec"
)

// DefaultEnv is the minimal environment passed to subprocesses.
// Security: we don't inherit the full parent environment — only these.
var DefaultEnv = []string{
	"PATH=/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin",
	"HOME=" + os.Getenv("HOME"),
	"USER=" + os.Getenv("USER"),
	"LANG=en_US.UTF-8",
	"LC_ALL=en_US.UTF-8",
}

// BuildCommand assembles a ResolvedCommand from the resolved implementation,
// interpolated command string, and working directory.
// Per Chapter 11.2.9-11.2.10.
func BuildCommand(s *spec.Spec, impl *spec.Implementation, params map[string]any,
	workspaceDir string, toolPath string) (*ResolvedCommand, error) {

	// Interpolate the template. Template text is normalized before
	// interpolation (see InterpolateTemplate), so interpolated values are
	// inserted verbatim.
	cmdStr, err := InterpolateTemplate(s, impl, params)
	if err != nil {
		return nil, fmt.Errorf("interpolate: %w", err)
	}
	cmdStr = strings.TrimSpace(cmdStr)

	// Determine working directory
	workDir := workspaceDir
	if impl.WorkingDirectory != "" {
		wd, err := interpolateString(impl.WorkingDirectory, params)
		if err != nil {
			return nil, fmt.Errorf("working_directory interpolation: %w", err)
		}
		workDir = strings.TrimSpace(wd)
	}

	// Build the argv
	isShell := NeedsShell(cmdStr)

	var args []string
	if isShell {
		// Command contains shell metacharacters — must use sh -c.
		// See F-052: why some v0.2 specs require shell execution.
		args = []string{"sh", "-c", cmdStr}
	} else {
		// Pure argv: tokenize the command string
		args = BuildArgv(cmdStr)
	}

	if len(args) == 0 {
		return nil, fmt.Errorf("empty command after interpolation (template produced empty output)")
	}

	// Build environment: minimal allowlist (no parent env inheritance)
	env := buildEnv(workDir)

	return &ResolvedCommand{
		Args:         args,
		IsShell:      isShell,
		WorkingDir:   workDir,
		Env:          env,
		SelectedImpl: impl,
		ToolName:     impl.Tool,
		ExecPath:     toolPath,
	}, nil
}

// buildEnv constructs the minimal environment for subprocess execution.
// Includes only the essential variables needed for tool execution.
func buildEnv(workDir string) []string {
	env := make([]string, len(DefaultEnv))
	copy(env, DefaultEnv)
	if workDir != "" {
		env = append(env, "PWD="+workDir)
	}
	// Carry over GIT_AUTHOR/COMMITTER env if present (needed for git commit)
	for _, key := range []string{
		"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL",
		"GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL",
		"GIT_CONFIG_GLOBAL", "GIT_CONFIG_SYSTEM",
		"TMPDIR", "TMP", "TEMP", // needed by mktemp
	} {
		if val := os.Getenv(key); val != "" {
			env = append(env, key+"="+val)
		}
	}
	return env
}

// normalizeCommand trims whitespace and collapses newlines + leading spaces
// within template text. Templates sometimes span multiple lines for
// readability; the resolver needs them on one line for shell execution.
// Preserves shell metacharacters (&&, |, etc.) which must stay intact.
//
// It must only be applied to template text before interpolation: applied
// to an interpolated command it would rewrite parameter values (newlines
// and runs of spaces inside quoted content), which corrupted write_file
// content and commit messages (#43).
func normalizeCommand(cmd string) string {
	// Split by newlines, trim each line, and rejoin with space
	// This handles templates like:
	//   git commit {flags}
	//              --message {msg}
	// → "git commit {flags} --message {msg}"
	var parts []string
	for _, line := range strings.Split(cmd, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			parts = append(parts, line)
		}
	}
	// Rejoin, but be careful with && and || — keep them on the same line
	result := strings.Join(parts, " ")
	// Collapse multiple consecutive spaces
	for strings.Contains(result, "  ") {
		result = strings.ReplaceAll(result, "  ", " ")
	}
	return strings.TrimSpace(result)
}

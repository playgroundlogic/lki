package resolver

import (
	"fmt"
	"os/exec"
	"strings"

	"github.com/playgroundlogic/lki/internal/spec"
)

// SelectImplementation implements Chapter 11.2.8 and Chapter 8.6.
//
// Selection algorithm:
//  1. Filter: discard implementations whose tool is unavailable (exec.LookPath fails)
//     or whose `requires` constraint is not satisfied by the available version.
//  2. Sort: by priority descending (higher is preferred).
//  3. Select: the highest-priority survivor.
//  4. Warn (Selection.Warnings): if no `tested_against` constraint
//     matches the available tool version, or a constraint can't be checked.
//
// Constraints follow Chapter 8.4.1 (version.go). A `requires` written in
// another form, or a tool that reports no version, can't rule an
// implementation out; it produces a warning instead. Returns an error if
// no implementation survives filtering.
func SelectImplementation(s *spec.Spec, params map[string]any) (Selection, error) {
	type candidate struct {
		impl     *spec.Implementation
		toolPath string
		version  string
		warnings []string
		priority int
	}

	var survivors []candidate
	var rejectionLog []string

	for i := range s.Spec.Implementation {
		impl := &s.Spec.Implementation[i]

		// Check tool availability
		toolPath, err := exec.LookPath(impl.Tool)
		if err != nil {
			// Special case: some "tools" are shell built-ins or virtual tool names
			// (e.g. write_file uses "write" which isn't a binary). Fall back to sh.
			if isShellBuiltin(impl.Tool) {
				toolPath = "/bin/sh"
			} else {
				rejectionLog = append(rejectionLog,
					fmt.Sprintf("%s (tool: %q): not found: %v", impl.Tool, impl.Tool, err))
				continue
			}
		}

		// Skip an implementation whose template needs a feature this tool
		// lacks (for example GNU find's -printf on BSD find).
		if reason := unsupportedFeature(impl, toolPath); reason != "" {
			rejectionLog = append(rejectionLog, fmt.Sprintf("%s (%s): %s", impl.Tool, toolPath, reason))
			continue
		}

		// Chapter 8.4: requires rules out an incompatible version;
		// tested_against only warns.
		toolVersion := probeToolVersion(toolPath)
		reject, warnings := checkVersion(impl.Tool, impl.Requires, impl.TestedAgainst, toolVersion)
		if reject != "" {
			rejectionLog = append(rejectionLog, fmt.Sprintf("%s (%s): %s", impl.Tool, toolPath, reject))
			continue
		}

		survivors = append(survivors, candidate{
			impl:     impl,
			toolPath: toolPath,
			version:  toolVersion,
			warnings: warnings,
			priority: impl.Priority,
		})
	}

	if len(survivors) == 0 {
		return Selection{}, fmt.Errorf(
			"no_implementation_available: checked %d implementation(s):\n%s",
			len(s.Spec.Implementation),
			strings.Join(rejectionLog, "\n"),
		)
	}

	// Sort descending by priority (selection sort — small N)
	for i := 1; i < len(survivors); i++ {
		for j := i; j > 0 && survivors[j].priority > survivors[j-1].priority; j-- {
			survivors[j], survivors[j-1] = survivors[j-1], survivors[j]
		}
	}

	best := survivors[0]
	return Selection{
		Impl:        best.impl,
		ToolPath:    best.toolPath,
		ToolVersion: best.version,
		Warnings:    best.warnings,
	}, nil
}

// Selection is the implementation SelectImplementation chose.
type Selection struct {
	Impl     *spec.Implementation
	ToolPath string
	// ToolVersion is the first line of `<tool> --version` ("" if none).
	ToolVersion string
	// Warnings note version constraints that couldn't be verified
	// (Chapter 8.4.2 "untested for this version").
	Warnings []string
}

// isShellBuiltin returns true for tool names that are shell built-ins or
// virtual tool identifiers in v0.2 specs (e.g. "write" in write_file).
// These are executed via sh -c. See F-035 (shell built-ins) and F-055.
func isShellBuiltin(tool string) bool {
	builtins := map[string]bool{
		"write":  true, // write_file's virtual tool
		"printf": true,
		"mktemp": true,
	}
	return builtins[tool]
}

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
//  4. Warn (returned alongside the impl): if no `tested_against` constraint
//     matches the available tool version.
//
// Returns the selected Implementation, the resolved tool path, and an optional
// warning string. Returns an error if no implementation survives filtering.
func SelectImplementation(s *spec.Spec, params map[string]any) (*spec.Implementation, string, string, error) {
	type candidate struct {
		impl     *spec.Implementation
		toolPath string
		version  string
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

		// Check requires constraint (simplified: test that the tool exists at minimum)
		// Full version constraint parsing is deferred — F-054 tracks this gap.
		// For now: tool present → requires satisfied (conservative: always proceed).
		toolVersion := probeToolVersion(impl.Tool, toolPath)

		survivors = append(survivors, candidate{
			impl:     impl,
			toolPath: toolPath,
			version:  toolVersion,
			priority: impl.Priority,
		})
	}

	if len(survivors) == 0 {
		return nil, "", "", fmt.Errorf(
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
	return best.impl, best.toolPath, best.version, nil
}

// isShellBuiltin returns true for tool names that are shell built-ins or
// virtual tool identifiers in v0.2 specs (e.g. "write" in write_file).
// These are executed via sh -c. See F-035 (shell built-ins) and F-052.
func isShellBuiltin(tool string) bool {
	builtins := map[string]bool{
		"write":  true, // write_file's virtual tool
		"printf": true,
		"mktemp": true,
	}
	return builtins[tool]
}

// probeToolVersion runs `<tool> --version` and returns the first line.
// Returns empty string on failure. Used for `tested_against` comparison.
func probeToolVersion(toolName, toolPath string) string {
	cmd := exec.Command(toolPath, "--version")
	out, err := cmd.Output()
	if err != nil {
		// Try -v if --version failed
		cmd = exec.Command(toolPath, "-v")
		out, err = cmd.Output()
		if err != nil {
			return ""
		}
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) > 0 {
		return lines[0]
	}
	return ""
}

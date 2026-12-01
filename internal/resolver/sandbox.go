package resolver

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/playgroundlogic/lki/internal/spec"
)

// Execution-time sandboxing (F-051, #12). Cedar authorizes a stoop at
// policy time; the sandbox is a second, OS-level fence around the
// subprocess that runs it, derived from the same intent spec and
// workspace, so the two can only disagree in the restrictive direction.
//
// Per stoop:
//   - writes are denied everywhere except the stoop's private temp
//     directory (exported as TMPDIR) and, when the intent declares a
//     filesystem write or delete or a state mutation, the workspace;
//   - network is denied unless the intent declares a network capability;
//   - reads are denied under $HOME except the workspace, the tool binary
//     and git's configuration (~/.gitconfig, ~/.config/git).
//
// macOS uses sandbox-exec; Linux uses Landlock through a re-exec helper
// (sandbox_linux.go). Elsewhere the sandbox is unavailable.

// SandboxMode selects how the resolver sandboxes execution.
type SandboxMode string

const (
	// SandboxAuto sandboxes when the platform supports it and otherwise
	// runs commands unsandboxed. The default.
	SandboxAuto SandboxMode = "auto"
	// SandboxRequire fails a stoop that can't be sandboxed.
	SandboxRequire SandboxMode = "require"
	// SandboxOff runs commands unsandboxed.
	SandboxOff SandboxMode = "off"
)

// SandboxEnv names the environment variable that sets the default mode.
const SandboxEnv = "LKI_SANDBOX"

// DefaultSandboxMode reads LKI_SANDBOX (auto, require or off; default auto).
func DefaultSandboxMode() SandboxMode {
	switch m := SandboxMode(strings.ToLower(strings.TrimSpace(os.Getenv(SandboxEnv)))); m {
	case SandboxRequire, SandboxOff:
		return m
	}
	return SandboxAuto
}

// SandboxPolicy is what one sandboxed command may touch. Paths are real
// (symlink-resolved) and absolute.
type SandboxPolicy struct {
	// WriteDirs are writable, with everything beneath them.
	WriteDirs []string `json:"write_dirs"`
	// ReadDeny, when set, is a directory whose contents can't be read,
	// except ReadAllow entries beneath it. Normally $HOME.
	ReadDeny string `json:"read_deny,omitempty"`
	// ReadAllow are readable even under ReadDeny.
	ReadAllow []string `json:"read_allow,omitempty"`
	// Network permits network access.
	Network bool `json:"network"`
}

// realPath resolves symlinks where it can; a path that doesn't exist yet
// is returned cleaned.
func realPath(p string) string {
	if p == "" {
		return ""
	}
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

// intentWrites reports whether the spec declares a filesystem write or
// delete, or a state mutation (a git commit writes the repository).
func intentWrites(s *spec.Spec) bool {
	c := s.Spec.Capability
	for _, f := range c.Filesystem {
		if f.Operation == "write" || f.Operation == "delete" {
			return true
		}
	}
	return len(c.StateMutation) > 0
}

// PolicyFor derives the sandbox policy for one stoop of intent s.
func PolicyFor(s *spec.Spec, workspace, execPath, tmpDir string) SandboxPolicy {
	ws := realPath(workspace)
	p := SandboxPolicy{Network: len(s.Spec.Capability.Network) > 0}
	if tmpDir != "" {
		p.WriteDirs = append(p.WriteDirs, realPath(tmpDir))
	}
	if ws != "" && intentWrites(s) {
		p.WriteDirs = append(p.WriteDirs, ws)
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" && home != "/" {
		home = realPath(home)
		p.ReadDeny = home
		for _, a := range []string{ws, realPath(execPath), filepath.Join(home, ".gitconfig"), filepath.Join(home, ".config", "git")} {
			if a != "" {
				p.ReadAllow = append(p.ReadAllow, a)
			}
		}
	}
	return p
}

// sandboxCommand wraps rc so it runs under p. It returns nil and a reason
// when this platform can't sandbox.
func sandboxCommand(rc *ResolvedCommand, p SandboxPolicy) (*ResolvedCommand, string) {
	if len(rc.Args) == 0 || !filepath.IsAbs(rc.Args[0]) {
		return nil, fmt.Sprintf("command path %q is not absolute", firstArg(rc.Args))
	}
	return platformSandbox(rc, p)
}

func firstArg(args []string) string {
	if len(args) == 0 {
		return ""
	}
	return args[0]
}

// withEnv returns env with key set to value (replacing any existing entry).
func withEnv(env []string, key, value string) []string {
	out := make([]string, 0, len(env)+1)
	for _, e := range env {
		if !strings.HasPrefix(e, key+"=") {
			out = append(out, e)
		}
	}
	return append(out, key+"="+value)
}

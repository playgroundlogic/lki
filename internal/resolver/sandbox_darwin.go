//go:build darwin

package resolver

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
)

const sandboxExec = "/usr/bin/sandbox-exec"

var (
	sandboxExecOnce sync.Once
	sandboxExecWhy  string // "" when sandbox-exec works
)

// sandboxExecUnavailable reports why sandbox-exec can't be used, or "".
func sandboxExecUnavailable() string {
	sandboxExecOnce.Do(func() {
		if _, err := os.Stat(sandboxExec); err != nil {
			sandboxExecWhy = "sandbox-exec not found"
			return
		}
		if out, err := exec.Command(sandboxExec, "-p", "(version 1)(allow default)", "/usr/bin/true").CombinedOutput(); err != nil {
			sandboxExecWhy = fmt.Sprintf("sandbox-exec does not run: %v %s", err, strings.TrimSpace(string(out)))
		}
	})
	return sandboxExecWhy
}

// darwinProfile renders p as a sandbox-exec (SBPL) profile. Paths are
// passed as -D parameters, never spliced into the profile text; params
// returns them in order.
func darwinProfile(p SandboxPolicy) (profile string, params []string) {
	var b strings.Builder
	b.WriteString("(version 1)\n(allow default)\n")
	if !p.Network {
		b.WriteString("(deny network*)\n(allow network* (remote unix))\n")
	}
	b.WriteString(`(deny file-write* (require-not (require-any (literal "/dev/null") (literal "/dev/tty") (literal "/dev/dtracehelper") (subpath "/dev/fd")`)
	for i, d := range p.WriteDirs {
		fmt.Fprintf(&b, ` (subpath (param "W%d"))`, i)
		params = append(params, fmt.Sprintf("W%d=%s", i, d))
	}
	b.WriteString(")))\n")
	if p.ReadDeny != "" {
		b.WriteString(`(deny file-read* (subpath (param "RDENY")))` + "\n")
		params = append(params, "RDENY="+p.ReadDeny)
		if len(p.ReadAllow) > 0 {
			b.WriteString("(allow file-read*")
			for i, a := range p.ReadAllow {
				fmt.Fprintf(&b, ` (subpath (param "R%d"))`, i)
				params = append(params, fmt.Sprintf("R%d=%s", i, a))
			}
			b.WriteString(")\n")
		}
		// stat and getcwd walk parent directories.
		b.WriteString("(allow file-read-metadata)\n")
	}
	return b.String(), params
}

func platformSandbox(rc *ResolvedCommand, p SandboxPolicy) (*ResolvedCommand, string) {
	if why := sandboxExecUnavailable(); why != "" {
		return nil, why
	}
	profile, params := darwinProfile(p)
	args := []string{sandboxExec}
	for _, kv := range params {
		args = append(args, "-D", kv)
	}
	args = append(args, "-p", profile)
	args = append(args, rc.Args...)

	out := *rc
	out.Args = args
	out.Sandboxed = true
	return &out, ""
}

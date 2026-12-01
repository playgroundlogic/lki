//go:build !darwin && !linux

package resolver

func platformSandbox(rc *ResolvedCommand, p SandboxPolicy) (*ResolvedCommand, string) {
	return nil, "no sandbox is implemented for this platform"
}

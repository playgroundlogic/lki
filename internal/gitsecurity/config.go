// Package gitsecurity provides command-scoped Git settings for the runtime.
package gitsecurity

// ConfigArgs overrides repository settings for Git versions supported by LKI.
func ConfigArgs() []string {
	return []string{"-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false"}
}

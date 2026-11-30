// Package version reports the module and LKI format versions used by the CLI tools.
package version

import (
	"fmt"
	"runtime/debug"
)

// Version can be overridden with -ldflags -X.
var Version = "dev"

const Format = "0.2"

// Current returns the release version, including for binaries built by go install.
func Current() string {
	if Version != "dev" {
		return Version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return Version
}

// Print writes a tool's module and format versions.
func Print(tool string) {
	fmt.Printf("%s %s (LKI format %s)\n", tool, Current(), Format)
}

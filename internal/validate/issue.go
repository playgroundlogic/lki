// Package validate implements validation of LKI specs against the v0.2
// format specification. It builds on internal/spec (parsing) and reports
// issues that pass parsing but violate format constraints.
package validate

import (
	"fmt"
	"strings"
)

// Severity distinguishes errors (reject the spec) from warnings (note the issue).
type Severity int

const (
	Error   Severity = iota // spec cannot be used; tooling must reject
	Warning                 // issue worth noting; tooling proceeds
)

func (s Severity) String() string {
	switch s {
	case Error:
		return "error"
	case Warning:
		return "warning"
	default:
		return "unknown"
	}
}

// Issue is one validation finding against a spec file.
type Issue struct {
	Severity Severity
	File     string // path to the spec file
	Line     int    // 1-based line number; 0 if not available
	Col      int    // 1-based column number; 0 if not available
	Section  string // format spec reference, e.g. "Chapter 4.1", "Chapter 7.3"
	Message  string // human-readable description
}

func (i Issue) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %s", i.Severity, i.Message)
	if i.Section != "" {
		fmt.Fprintf(&b, " [%s]", i.Section)
	}
	if i.File != "" {
		loc := i.File
		if i.Line > 0 {
			loc += fmt.Sprintf(":%d", i.Line)
			if i.Col > 0 {
				loc += fmt.Sprintf(":%d", i.Col)
			}
		}
		fmt.Fprintf(&b, " (%s)", loc)
	}
	return b.String()
}

// Issues is a slice of Issue values with helper methods.
type Issues []Issue

// HasErrors reports whether any issue has Error severity.
func (is Issues) HasErrors() bool {
	for _, i := range is {
		if i.Severity == Error {
			return true
		}
	}
	return false
}

// Errors returns only the Error-severity issues.
func (is Issues) Errors() Issues {
	var out Issues
	for _, i := range is {
		if i.Severity == Error {
			out = append(out, i)
		}
	}
	return out
}

// Warnings returns only the Warning-severity issues.
func (is Issues) Warnings() Issues {
	var out Issues
	for _, i := range is {
		if i.Severity == Warning {
			out = append(out, i)
		}
	}
	return out
}

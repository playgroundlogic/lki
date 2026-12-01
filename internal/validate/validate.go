package validate

import (
	"github.com/playgroundlogic/lki/internal/spec"
	"github.com/playgroundlogic/lki/internal/types"
)

// Config carries paths to external registries and validation options.
type Config struct {
	TypeRegistryDir string // path to types/v0.x/ (may be empty or placeholder)
	ToolRegistryDir string // path to registries/tools/v0.x/ (may be empty or placeholder)
	Strict          bool   // treat warnings as errors
	// Registries are the loaded v0.3+ registries by format version
	// ("0.3"). Specs at a format with a registry here are resolved against
	// it (design/v0.3-registries.md); others use the v0.2 checks above.
	Registries map[string]*types.Registry
}

// Validate runs all validation checks on s and returns the full issue list.
// An empty (nil) Issues slice means the spec is valid per the checks run.
func Validate(s *spec.Spec, cfg Config) Issues {
	var issues Issues

	v := &validator{s: s, cfg: cfg}

	// Run validation passes in order. Each pass appends to issues.
	issues = append(issues, v.checkTopLevel()...)
	issues = append(issues, v.checkSignature()...)
	issues = append(issues, v.checkConstraints()...)
	issues = append(issues, v.checkCapabilities()...)
	issues = append(issues, v.checkImplementations()...)
	issues = append(issues, v.checkExamples()...)
	issues = append(issues, v.checkAntiPatterns()...)
	issues = append(issues, v.checkTypeRegistry()...)
	issues = append(issues, v.checkToolRegistry()...)
	issues = append(issues, v.checkGrammarV03()...)

	return issues
}

// validator holds shared state for a single spec validation run.
type validator struct {
	s   *spec.Spec
	cfg Config
}

// err appends an Error-severity issue.
func (v *validator) err(section, msg string) Issue {
	return Issue{Severity: Error, File: v.s.Path, Section: section, Message: msg}
}

// warn appends a Warning-severity issue.
func (v *validator) warn(section, msg string) Issue {
	return Issue{Severity: Warning, File: v.s.Path, Section: section, Message: msg}
}

// errLine is like err but with a line number (from yaml.v3 Node).
func (v *validator) errLine(section string, line, col int, msg string) Issue {
	return Issue{Severity: Error, File: v.s.Path, Line: line, Col: col, Section: section, Message: msg}
}

// warnLine is like warn but with a line number.
func (v *validator) warnLine(section string, line, col int, msg string) Issue {
	return Issue{Severity: Warning, File: v.s.Path, Line: line, Col: col, Section: section, Message: msg}
}

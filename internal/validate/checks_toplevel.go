package validate

import (
	"fmt"
	"strings"

	"github.com/playgroundlogic/lki/internal/spec"
)

// checkTopLevel validates the top-level structure of the spec.
// LKI_FORMAT_v0.2.md Chapter 3
func (v *validator) checkTopLevel() Issues {
	var issues Issues
	s := v.s

	// Chapter 3: lki_version must be a supported format (checked by parser; format violation if absent)
	if s.LKIVersion == "" {
		issues = append(issues, v.err("Chapter 3", "missing required field: lki_version"))
	} else if !spec.IsSupportedFormatVersion(s.LKIVersion) {
		// Parser already returns ErrUnsupportedFormatVersion for other versions,
		// so this case only fires if somehow a different version slips through.
		issues = append(issues, v.err("Chapter 3", fmt.Sprintf("lki_version %q is not supported by this validator; supported: %s", s.LKIVersion, strings.Join(spec.SupportedFormatVersions, ", "))))
	}

	// Chapter 3: spec.intent must be a non-empty snake_case identifier
	if s.Spec.Intent == "" {
		issues = append(issues, v.err("Chapter 3", "missing required field: spec.intent"))
	} else if !isSnakeCase(s.Spec.Intent) {
		issues = append(issues, v.err("Chapter 3", fmt.Sprintf("spec.intent %q must be snake_case", s.Spec.Intent)))
	}

	// Chapter 3: spec.intent_version must be a valid semver string
	if s.Spec.IntentVersion == "" {
		issues = append(issues, v.err("Chapter 3", "missing required field: spec.intent_version"))
	} else if !isSemver(s.Spec.IntentVersion) {
		issues = append(issues, v.err("Chapter 3", fmt.Sprintf("spec.intent_version %q is not a valid semver string (expected N.N.N)", s.Spec.IntentVersion)))
	}

	// Chapter 3: spec.description must be non-empty
	if s.Spec.Description == "" {
		issues = append(issues, v.err("Chapter 3", "missing required field: spec.description"))
	}

	// Chapter 3: spec.behavior must be non-empty
	if s.Spec.Behavior == "" {
		issues = append(issues, v.err("Chapter 3", "missing required field: spec.behavior"))
	}

	// Chapter 3: spec.implementation must have at least one entry
	if len(s.Spec.Implementation) == 0 {
		issues = append(issues, v.err("Chapter 3", "spec.implementation must have at least one entry"))
	}

	return issues
}

// isSnakeCase reports whether s is a valid snake_case identifier:
// lowercase letters, digits, underscores; must start with a letter.
func isSnakeCase(s string) bool {
	if s == "" {
		return false
	}
	if s[0] < 'a' || s[0] > 'z' {
		return false
	}
	for _, ch := range s[1:] {
		if !((ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '_') {
			return false
		}
	}
	return true
}

// isSemver reports whether s matches N.N.N semver form.
func isSemver(s string) bool {
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return false
	}
	for _, p := range parts {
		if p == "" {
			return false
		}
		for _, ch := range p {
			if ch < '0' || ch > '9' {
				return false
			}
		}
	}
	return true
}

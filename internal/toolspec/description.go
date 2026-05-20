package toolspec

import (
	"fmt"
	"strings"

	"github.com/playgroundlogic/lki/internal/spec"
)

// descMaxWords is the soft cap on description word count.
// We aim for 200-500 words; trim if we'd exceed 600.
const descMaxWords = 600

// ComposeDescription builds a tool description from a spec's fields.
//
// Priority order when trimming for length:
//  1. spec.description (always included)
//  2. spec.behavior (always included, trimmed to key sentences if very long)
//  3. cross_parameter_constraints
//  4. first example
//  5. first anti-pattern
//  6. additional examples (up to 2 total)
//  7. additional anti-patterns (up to 2 total)
func ComposeDescription(s *spec.Spec) string {
	var parts []string

	// 1. One-line description — always included
	if s.Spec.Description != "" {
		parts = append(parts, s.Spec.Description)
	}

	// 2. Behavior — trim to first 5 sentences if very long
	if s.Spec.Behavior != "" {
		behavior := strings.TrimSpace(s.Spec.Behavior)
		parts = append(parts, behavior)
	}

	// 3. Cross-parameter constraints — flatten to prose
	var constraints []string
	for _, cc := range s.Spec.Constraints.CrossParameterConstraints {
		if cc.Description != "" {
			constraints = append(constraints, cc.Description+".")
		}
	}
	for _, pc := range s.Spec.Constraints.ParameterConstraints {
		if pc.Rule != "" {
			constraints = append(constraints, fmt.Sprintf("Parameter %s: %s.", pc.Parameter, pc.Rule))
		}
	}
	if len(constraints) > 0 {
		parts = append(parts, "Constraints: "+strings.Join(constraints, " "))
	}

	// Check word count before adding examples/anti-patterns
	current := strings.Join(parts, "\n\n")
	if wordCount(current) >= descMaxWords {
		return trimToWords(current, descMaxWords)
	}

	// 4-6. Up to 2 examples
	examplesAdded := 0
	for _, ex := range s.Spec.Examples {
		if examplesAdded >= 2 {
			break
		}
		exText := formatExample(ex)
		candidate := current + "\n\n" + exText
		if wordCount(candidate) <= descMaxWords {
			parts = append(parts, exText)
			current = strings.Join(parts, "\n\n")
			examplesAdded++
		}
	}

	// 5-7. Up to 2 anti-patterns
	antiPatternsAdded := 0
	for _, ap := range s.Spec.AntiPatterns {
		if antiPatternsAdded >= 2 {
			break
		}
		apText := formatAntiPattern(ap)
		candidate := current + "\n\n" + apText
		if wordCount(candidate) <= descMaxWords {
			parts = append(parts, apText)
			current = strings.Join(parts, "\n\n")
			antiPatternsAdded++
		}
	}

	return strings.TrimSpace(strings.Join(parts, "\n\n"))
}

// formatExample renders a spec example as a prose pattern for use in a description.
func formatExample(ex spec.Example) string {
	var b strings.Builder
	desc := ex.Description
	if desc == "" {
		desc = "Example"
	}
	b.WriteString(fmt.Sprintf("Example — %s:", desc))
	if len(ex.Intent) > 0 {
		b.WriteString(" Call with ")
		var params []string
		for k, v := range ex.Intent {
			params = append(params, fmt.Sprintf("%s=%q", k, fmt.Sprintf("%v", v)))
		}
		b.WriteString(strings.Join(params, ", "))
		b.WriteString(".")
	}
	if ex.Notes != "" {
		b.WriteString(" ")
		b.WriteString(strings.TrimSpace(ex.Notes))
	}
	return b.String()
}

// formatAntiPattern renders a spec anti-pattern as a "do NOT" warning in a description.
func formatAntiPattern(ap spec.AntiPattern) string {
	reason := strings.TrimSpace(ap.Reason)
	// Trim to first sentence
	if i := strings.IndexByte(reason, '.'); i >= 0 {
		reason = reason[:i+1]
	}
	return fmt.Sprintf("Do NOT use this for: %s", reason)
}

// wordCount returns the approximate word count of a string.
func wordCount(s string) int {
	return len(strings.Fields(s))
}

// trimToWords returns a string trimmed to at most n words.
func trimToWords(s string, n int) string {
	words := strings.Fields(s)
	if len(words) <= n {
		return s
	}
	return strings.Join(words[:n], " ") + "…"
}

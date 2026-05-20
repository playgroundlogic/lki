package validate

import (
	"fmt"
	"strings"
)

// checkConstraints validates the constraints section.
// LKI_FORMAT_v0.2.md Chapter 4.2
func (v *validator) checkConstraints() Issues {
	var issues Issues
	params := v.declaredParamNames()
	c := v.s.Spec.Constraints

	// parameter_constraints: each must reference a declared parameter
	for i, pc := range c.ParameterConstraints {
		loc := fmt.Sprintf("spec.constraints.parameter_constraints[%d]", i)
		if pc.Parameter == "" {
			issues = append(issues, v.err("Chapter 4.2", fmt.Sprintf("%s: parameter field is required", loc)))
		} else if !params[pc.Parameter] {
			issues = append(issues, v.err("Chapter 4.2", fmt.Sprintf("%s: references undeclared parameter %q", loc, pc.Parameter)))
		}
		if pc.Rule == "" {
			issues = append(issues, v.err("Chapter 4.2", fmt.Sprintf("%s: rule field is required", loc)))
		}
	}

	// cross_parameter_constraints: each must have description and rule
	for i, cc := range c.CrossParameterConstraints {
		loc := fmt.Sprintf("spec.constraints.cross_parameter_constraints[%d]", i)
		if cc.Description == "" {
			issues = append(issues, v.warn("Chapter 4.2", fmt.Sprintf("%s: description field is missing", loc)))
		}
		if cc.Rule == "" {
			issues = append(issues, v.err("Chapter 4.2", fmt.Sprintf("%s: rule field is required", loc)))
		}
		// Note: deep expression parsing (parameter reference validation in rules)
		// is deferred — the lightweight token extractor produces too many false
		// positives for type names and enum values used in expressions.
		// See lki-validate implementation notes for the deferred grammar work.
	}

	// resolver_constraints: each entry must reference a declared parameter
	for category, entries := range v.s.Spec.ResolverConstraints {
		for i, rc := range entries {
			loc := fmt.Sprintf("spec.resolver_constraints.%s[%d]", category, i)
			if rc.Parameter == "" {
				issues = append(issues, v.err("Chapter 4.3", fmt.Sprintf("%s: parameter field is required", loc)))
			} else if !params[rc.Parameter] {
				issues = append(issues, v.err("Chapter 4.3", fmt.Sprintf("%s: references undeclared parameter %q", loc, rc.Parameter)))
			}
			if rc.Rule == "" {
				issues = append(issues, v.err("Chapter 4.3", fmt.Sprintf("%s: rule field is required", loc)))
			}
			if rc.Reason == "" {
				issues = append(issues, v.warn("Chapter 4.3", fmt.Sprintf("%s: reason field is missing (informational but expected)", loc)))
			}
		}
	}

	return issues
}

// checkParamRefsInExpression finds bare identifiers in an expression string and
// checks they are declared parameters. This is a lightweight check: it looks for
// identifiers that are not keywords and not attribute-qualified (no dot prefix).
// LKI_FORMAT_v0.2.md Chapter 6
func (v *validator) checkParamRefsInExpression(expr string, params map[string]bool, location string) Issues {
	var issues Issues

	// Extract word tokens from the expression. A token that is:
	//   - lowercase
	//   - not a keyword
	//   - appears as a standalone word or as the prefix of "word.attribute"
	// is treated as a potential parameter reference.
	keywords := map[string]bool{
		"is": true, "not": true, "null": true, "true": true, "false": true,
		"and": true, "or": true, "in": true, "implies": true, "contains": true,
		"starts_with": true, "ends_with": true, "matches": true, "all_within": true,
	}

	for _, token := range extractIdentifiers(expr) {
		if keywords[token] {
			continue
		}
		// If token looks like a parameter name (snake_case, not a type ref)
		if isSnakeCase(token) && !params[token] {
			issues = append(issues, v.warn("Chapter 6.4", fmt.Sprintf("%s: expression references %q which is not a declared parameter (may be valid attribute or contextual reference)", location, token)))
		}
	}
	return issues
}

// extractIdentifiers extracts bare identifier tokens from an expression string.
// Stops at operators, punctuation, and quoted strings.
func extractIdentifiers(expr string) []string {
	var tokens []string
	// Simple tokenizer: split by non-identifier characters
	current := strings.Builder{}
	inQuote := false
	for i, ch := range expr {
		_ = i
		if ch == '"' {
			inQuote = !inQuote
			if current.Len() > 0 {
				tok := current.String()
				// Only keep the first segment before any dot
				if dotIdx := strings.Index(tok, "."); dotIdx >= 0 {
					tok = tok[:dotIdx]
				}
				tokens = append(tokens, tok)
				current.Reset()
			}
			continue
		}
		if inQuote {
			continue
		}
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_' || ch == '.' {
			current.WriteRune(ch)
		} else {
			if current.Len() > 0 {
				tok := current.String()
				if dotIdx := strings.Index(tok, "."); dotIdx >= 0 {
					tok = tok[:dotIdx]
				}
				tokens = append(tokens, tok)
				current.Reset()
			}
		}
	}
	if current.Len() > 0 {
		tok := current.String()
		if dotIdx := strings.Index(tok, "."); dotIdx >= 0 {
			tok = tok[:dotIdx]
		}
		tokens = append(tokens, tok)
	}
	return tokens
}

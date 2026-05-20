package validate

import (
	"fmt"
	"strings"
)

// checkSignature validates the signature section.
// LKI_FORMAT_v0.2.md Chapter 4.1
func (v *validator) checkSignature() Issues {
	var issues Issues
	sig := v.s.Spec.Signature

	if len(sig.Inputs) == 0 && sig.Output.Type == "" {
		issues = append(issues, v.warn("Chapter 4.1", "spec.signature has no inputs and no output type declared"))
	}

	// Check each input parameter's fields
	issues = append(issues, v.checkSignatureParamFields()...)

	// Check output
	if sig.Output.Type == "" {
		issues = append(issues, v.err("Chapter 4.1", "spec.signature.output.type is required"))
	}

	// streaming must be one of the allowed values if present
	if sig.Output.Streaming != "" {
		allowed := map[string]bool{"bounded": true, "paginated": true, "streamed": true}
		if !allowed[sig.Output.Streaming] {
			issues = append(issues, v.err("Chapter 4.1", fmt.Sprintf("spec.signature.output.streaming %q must be one of: bounded, paginated, streamed", sig.Output.Streaming)))
		}
	}

	return issues
}

// checkSignatureParameters validates all declared parameters and returns
// the set of parameter names for cross-reference checks.
func (v *validator) declaredParamNames() map[string]bool {
	names := make(map[string]bool)
	for _, p := range v.s.Spec.Signature.Inputs {
		names[p.Name] = true
	}
	return names
}

// checkSignatureParamRules validates each parameter's type reference and inline constraint.
// Called from checkSignature.
func (v *validator) checkSignatureParamFields() Issues {
	var issues Issues
	for i, p := range v.s.Spec.Signature.Inputs {
		loc := fmt.Sprintf("spec.signature.inputs[%d] (%s)", i, p.Name)

		// name must be present and snake_case
		if p.Name == "" {
			issues = append(issues, v.err("Chapter 4.1", fmt.Sprintf("%s: parameter name is required", loc)))
		} else if !isSnakeCase(p.Name) {
			issues = append(issues, v.err("Chapter 4.1", fmt.Sprintf("%s: parameter name %q must be snake_case", loc, p.Name)))
		}

		// type must be present
		if p.Type == "" {
			issues = append(issues, v.err("Chapter 4.1", fmt.Sprintf("%s: parameter type is required", loc)))
		} else {
			issues = append(issues, v.checkTypeRef(p.Type, loc)...)
		}

		// is_resource_bound is valid on any bounded scalar type (Duration, Bytes, int, etc.)
		// per Chapter 9.3.2; no type restriction enforced here.
	}
	return issues
}

// checkTypeRef validates a type reference string against known types.
// Returns issues if the reference is syntactically invalid.
// Registry-resolution warnings are handled by checkTypeRegistry.
// LKI_FORMAT_v0.2.md Chapter 5
func (v *validator) checkTypeRef(typeRef, location string) Issues {
	var issues Issues
	// Known primitive types need no version suffix
	primitives := map[string]bool{
		"string": true, "int": true, "float": true, "bool": true, "bytes": true,
	}
	if primitives[typeRef] {
		return nil
	}

	// Compound types: list<T>, map<K,V>, enum<...>, union<...>
	if strings.HasPrefix(typeRef, "list<") || strings.HasPrefix(typeRef, "map<") ||
		strings.HasPrefix(typeRef, "enum<") || strings.HasPrefix(typeRef, "union<") {
		// Basic shape check: must end with >
		if !strings.HasSuffix(typeRef, ">") {
			issues = append(issues, v.err("Chapter 5", fmt.Sprintf("%s: malformed compound type %q (missing closing >)", location, typeRef)))
		}
		return issues
	}

	// Structured types must have @Major.x version suffix: TypeName@N.x
	if !strings.Contains(typeRef, "@") {
		issues = append(issues, v.err("Chapter 5", fmt.Sprintf("%s: type reference %q must include version suffix (e.g. TypeName@1.x) or be a primitive type", location, typeRef)))
		return issues
	}

	parts := strings.SplitN(typeRef, "@", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		issues = append(issues, v.err("Chapter 5", fmt.Sprintf("%s: malformed type reference %q", location, typeRef)))
		return issues
	}

	// Version suffix must be of form N.x or N (where N is a digit)
	version := parts[1]
	if !isTypeVersion(version) {
		issues = append(issues, v.err("Chapter 5", fmt.Sprintf("%s: type reference %q has invalid version %q (expected N.x format)", location, typeRef, version)))
	}

	return issues
}

// isTypeVersion reports whether s is a valid type version suffix: "N.x" or "N.N".
func isTypeVersion(s string) bool {
	// Accept patterns like: "1.x", "1.2", "1.2.x", "2.x"
	parts := strings.Split(s, ".")
	if len(parts) < 2 {
		return false
	}
	// First part must be a digit string
	for _, ch := range parts[0] {
		if ch < '0' || ch > '9' {
			return false
		}
	}
	return true
}

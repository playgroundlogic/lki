package resolver

import (
	"fmt"
	"os"
	"strings"

	"github.com/playgroundlogic/lki/internal/spec"
)

// ValidateParameters validates intent parameters against the spec's signature
// per Chapter 11.2.1 and 11.2.2.
//
// Checks:
//   - Required parameters are present
//   - Types are syntactically valid (deep type parsing deferred — F-042)
//   - Parameter-level constraints (spec.Parameter.Constraint) are evaluated
//     when the constraint is a simple form the resolver can check
//
// Returns a ValidationResult. Invalid ValidationResult means the stoop
// should fail with intent_outcome: Error, execution.error.type: "constraint_violation".
func ValidateParameters(s *spec.Spec, params map[string]any) ValidationResult {
	dir, _ := os.Getwd()
	return validateParameters(s, params, dir)
}

func validateParameters(s *spec.Spec, params map[string]any, workspace string) ValidationResult {
	result := ValidationResult{Valid: true}

	for _, p := range s.Spec.Signature.Inputs {
		val, present := params[p.Name]

		// Required parameters must be present
		if !p.Optional && (p.Default == nil) {
			if !present || val == nil || val == "" {
				result.Valid = false
				result.Errors = append(result.Errors, ValidationError{
					Parameter: p.Name,
					Message:   "required parameter is missing",
				})
				continue
			}
		}

		// If not present and optional, apply default
		if !present || val == nil {
			if p.Default != nil {
				params[p.Name] = p.Default
			}
			continue
		}

		// Basic type compatibility check
		if err := checkTypeCompatibility(p.Name, p.Type, val); err != nil {
			result.Valid = false
			result.Errors = append(result.Errors, ValidationError{
				Parameter: p.Name,
				Message:   err.Error(),
			})
		}
	}

	if err := spec.NormalizeNetworkValues(s, params); err != nil {
		result.Errors = append(result.Errors, ValidationError{Message: err.Error()})
	}
	// Resolver constraints (Chapter 11.2.2)
	result.Errors = append(result.Errors, checkResolverConstraints(s, params, workspace)...)
	if len(result.Errors) > 0 {
		result.Valid = false
	}

	return result
}

// checkTypeCompatibility does a lightweight type check — enough to catch
// obviously wrong inputs without implementing the full type catalog.
// Deep type parsing (URL canonicalization, FilePath normalization, etc.) is
// deferred to Session 6 / future work. F-053 tracks this gap.
func checkTypeCompatibility(name, lkiType string, val any) error {
	switch {
	case lkiType == "bool":
		switch val.(type) {
		case bool:
			return nil
		default:
			return fmt.Errorf("expected bool, got %T", val)
		}
	case lkiType == "int" || lkiType == "integer":
		switch val.(type) {
		case int, int64, float64:
			return nil
		default:
			return fmt.Errorf("expected int, got %T", val)
		}
	case lkiType == "string":
		switch val.(type) {
		case string:
			return nil
		default:
			return fmt.Errorf("expected string, got %T", val)
		}
	case strings.HasPrefix(lkiType, "list<"):
		switch val.(type) {
		case []any, []string:
			return nil
		default:
			return fmt.Errorf("expected list, got %T", val)
		}
	case strings.HasPrefix(lkiType, "enum<"):
		// Validate value against declared enum members
		s, ok := val.(string)
		if !ok {
			return fmt.Errorf("enum value must be a string, got %T", val)
		}
		// Extract enum members: enum<GET, HEAD> → ["GET", "HEAD"]
		inner := strings.TrimPrefix(strings.TrimSuffix(lkiType, ">"), "enum<")
		members := strings.Split(inner, ",")
		for _, m := range members {
			if strings.TrimSpace(m) == s {
				return nil
			}
		}
		return fmt.Errorf("value %q is not a valid enum value for %s", s, lkiType)
	}
	// For complex types (URL@1.x, FilePath@1.x, Duration@1.x, map<K,V>):
	// accept as-is; deep validation is future work.
	return nil
}

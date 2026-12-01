package toolspec

import (
	"fmt"
	"sort"
	"strings"

	"github.com/playgroundlogic/lki/internal/spec"
)

// BuildSchema generates a JSON Schema (draft-07) for an LKI spec's signature.
func BuildSchema(s *spec.Spec) Schema {
	props := make(map[string]Property, len(s.Spec.Signature.Inputs))
	var required []string

	for _, p := range s.Spec.Signature.Inputs {
		prop := paramToProperty(p)
		props[p.Name] = prop
		// Required means the caller must supply it: not optional and no
		// default. This matches the resolver, which fills in defaults.
		if !p.Optional && p.Default == nil {
			required = append(required, p.Name)
		}
	}

	// Sort required for stability
	sort.Strings(required)

	return Schema{
		Type:       "object",
		Properties: props,
		Required:   required,
	}
}

// paramToProperty converts one LKI parameter to a JSON Schema Property.
func paramToProperty(p spec.Parameter) Property {
	prop := lkiTypeToProperty(p.Type)

	// Add description: combine spec description and constraint
	var descParts []string
	if p.Description != "" {
		descParts = append(descParts, p.Description)
	}
	if p.Constraint != "" {
		descParts = append(descParts, fmt.Sprintf("Constraint: %s.", p.Constraint))
	}
	if p.IsResourceBound {
		descParts = append(descParts, "This parameter is resource-bound: its value constrains Cedar policy evaluation.")
	}
	if len(descParts) > 0 {
		prop.Description = strings.Join(descParts, " ")
	}

	// Carry default if present
	if p.Default != nil {
		prop.Default = p.Default
	}

	return prop
}

// lkiTypeToProperty maps an LKI type string to a JSON Schema Property.
// Falls back to {"type": "string"} with description for unrecognized types.
func lkiTypeToProperty(lkiType string) Property {
	// Strip @version suffix: "URL@1.x" → "URL", "FilePath@1.x" → "FilePath"
	base := lkiType
	if i := strings.Index(base, "@"); i >= 0 {
		base = base[:i]
	}

	switch base {
	// ── Primitives ───────────────────────────────────────────────────────────
	case "string":
		return Property{Type: "string"}
	case "int":
		return Property{Type: "integer"}
	case "float":
		return Property{Type: "number"}
	case "bool":
		return Property{Type: "boolean"}
	case "bytes":
		return Property{
			Type:        "string",
			Format:      "byte",
			Description: "Base64-encoded bytes.",
		}

	// ── Structured types ─────────────────────────────────────────────────────
	case "URL":
		return Property{
			Type:        "string",
			Format:      "uri",
			Description: "A URL. Scheme must be http or https.",
		}
	case "FilePath":
		return Property{
			Type:        "string",
			Description: "A filesystem path. Absolute paths are recommended.",
		}
	case "Duration":
		return Property{
			Type:    "string",
			Pattern: `^(\d+h)?(\d+m)?(\d+s)?$`,
			Description: "A duration string. Examples: \"30s\", \"5m\", \"1h30m\". " +
				"All components are optional but at least one must be present.",
		}
	case "Regex":
		return Property{
			Type:        "string",
			Description: "A regular expression pattern.",
		}
	case "Bytes":
		return Property{
			Type:        "string",
			Format:      "byte",
			Description: "Base64-encoded bytes.",
		}

	// ── Compound types ────────────────────────────────────────────────────────
	default:
		if strings.HasPrefix(lkiType, "list<") {
			inner := extractTypeParam(lkiType, "list<")
			items := lkiTypeToProperty(inner)
			return Property{
				Type:  "array",
				Items: &items,
			}
		}
		if strings.HasPrefix(lkiType, "map<") {
			// map<K,V> → object with additionalProperties typed as V
			inner := extractMapValueType(lkiType)
			valProp := lkiTypeToProperty(inner)
			return Property{
				Type:                 "object",
				AdditionalProperties: &valProp,
			}
		}
		if strings.HasPrefix(lkiType, "enum<") {
			values := extractEnumValues(lkiType)
			return Property{
				Type: "string",
				Enum: values,
			}
		}
		if strings.HasPrefix(lkiType, "union<") {
			// union<A | B | C> → string with description listing the options
			return Property{
				Type:        "string",
				Description: fmt.Sprintf("One of: %s.", strings.TrimPrefix(strings.TrimSuffix(lkiType, ">"), "union<")),
			}
		}

		// Unknown type: fall back to string with the type name in description
		return Property{
			Type:        "string",
			Description: fmt.Sprintf("Value of type %s.", lkiType),
		}
	}
}

// extractTypeParam extracts the type parameter from a parameterized type like
// "list<FilePath@1.x>" → "FilePath@1.x".
func extractTypeParam(s, prefix string) string {
	inner := strings.TrimPrefix(s, prefix)
	inner = strings.TrimSuffix(inner, ">")
	return strings.TrimSpace(inner)
}

// extractMapValueType extracts the value type from "map<K,V>" → "V".
func extractMapValueType(s string) string {
	inner := extractTypeParam(s, "map<")
	parts := strings.SplitN(inner, ",", 2)
	if len(parts) == 2 {
		return strings.TrimSpace(parts[1])
	}
	return "string"
}

// extractEnumValues extracts the values from "enum<A, B, C>" → ["A", "B", "C"].
func extractEnumValues(s string) []string {
	inner := extractTypeParam(s, "enum<")
	parts := strings.Split(inner, ",")
	result := make([]string, 0, len(parts))
	for _, p := range parts {
		v := strings.TrimSpace(p)
		if v != "" {
			result = append(result, v)
		}
	}
	return result
}

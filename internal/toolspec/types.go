package toolspec

// ToolDef is a provider-neutral tool definition produced from an LKI spec.
// Provider-specific emitters translate this to their wire format.
type ToolDef struct {
	// Name is the LKI intent name (snake_case).
	Name string

	// Description is the composed description combining spec fields.
	// Typically 200-500 words.
	Description string

	// InputSchema is a JSON Schema (draft-07) describing the tool's inputs.
	InputSchema Schema
}

// Schema is a JSON Schema object for a tool's input parameters.
type Schema struct {
	Type        string              `json:"type"`
	Properties  map[string]Property `json:"properties,omitempty"`
	Required    []string            `json:"required,omitempty"`
	Description string              `json:"description,omitempty"`
}

// Property is one property in a JSON Schema object.
type Property struct {
	Type        string   `json:"type,omitempty"`
	Format      string   `json:"format,omitempty"`
	Description string   `json:"description,omitempty"`
	Pattern     string   `json:"pattern,omitempty"`
	Enum        []string `json:"enum,omitempty"`
	Default     any      `json:"default,omitempty"`
	Examples    []any    `json:"examples,omitempty"`
	// For array types
	Items *Property `json:"items,omitempty"`
	// For object types
	AdditionalProperties *Property `json:"additionalProperties,omitempty"`
}

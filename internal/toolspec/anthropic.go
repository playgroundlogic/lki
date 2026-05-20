package toolspec

import (
	"github.com/anthropics/anthropic-sdk-go"
	"github.com/playgroundlogic/lki/internal/spec"
)

// FromSpec produces a ToolDef from a single parsed LKI spec.
func FromSpec(s *spec.Spec) ToolDef {
	return ToolDef{
		Name:        s.Spec.Intent,
		Description: ComposeDescription(s),
		InputSchema: BuildSchema(s),
	}
}

// ToAnthropicTool converts a ToolDef to an Anthropic SDK ToolParam.
// The returned ToolParam is ready to pass in MessageNewParams.Tools.
func ToAnthropicTool(def ToolDef) anthropic.ToolParam {
	// Convert our Schema → Anthropic's ToolInputSchemaParam
	// Properties is map[string]any in Anthropic's API
	propsAny := make(map[string]any, len(def.InputSchema.Properties))
	for name, prop := range def.InputSchema.Properties {
		propsAny[name] = propertyToAny(prop)
	}

	schema := anthropic.ToolInputSchemaParam{
		Properties: propsAny,
	}
	if len(def.InputSchema.Required) > 0 {
		schema.Required = def.InputSchema.Required
	}

	tp := anthropic.ToolParam{
		Name:        def.Name,
		InputSchema: schema,
	}
	if def.Description != "" {
		tp.Description = anthropic.String(def.Description)
	}
	return tp
}

// ToAnthropicTools converts a slice of ToolDefs to Anthropic SDK ToolUnionParams.
func ToAnthropicTools(defs []ToolDef) []anthropic.ToolUnionParam {
	result := make([]anthropic.ToolUnionParam, len(defs))
	for i, def := range defs {
		tp := ToAnthropicTool(def)
		result[i] = anthropic.ToolUnionParam{OfTool: &tp}
	}
	return result
}

// FromSpecs produces ToolDefs from a slice of parsed specs.
func FromSpecs(specs []*spec.Spec) []ToolDef {
	defs := make([]ToolDef, len(specs))
	for i, s := range specs {
		defs[i] = FromSpec(s)
	}
	return defs
}

// propertyToAny converts our typed Property to map[string]any for the SDK.
func propertyToAny(p Property) map[string]any {
	m := make(map[string]any)
	if p.Type != "" {
		m["type"] = p.Type
	}
	if p.Format != "" {
		m["format"] = p.Format
	}
	if p.Description != "" {
		m["description"] = p.Description
	}
	if p.Pattern != "" {
		m["pattern"] = p.Pattern
	}
	if len(p.Enum) > 0 {
		m["enum"] = p.Enum
	}
	if p.Default != nil {
		m["default"] = p.Default
	}
	if len(p.Examples) > 0 {
		m["examples"] = p.Examples
	}
	if p.Items != nil {
		m["items"] = propertyToAny(*p.Items)
	}
	if p.AdditionalProperties != nil {
		m["additionalProperties"] = propertyToAny(*p.AdditionalProperties)
	}
	return m
}

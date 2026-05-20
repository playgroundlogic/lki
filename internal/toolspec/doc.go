// Package toolspec produces provider-specific agent tool definitions from LKI specs.
//
// An LKI spec is rich in signal useful for tool definition quality:
// parameter types, constraints, examples, and anti-patterns all contribute to
// model first-time-right invocation rates. This package extracts that signal.
//
// Currently supported providers:
//   - Anthropic (claude-*): EmitAnthropic
//
// The package is structured for provider-agnosticism: each provider has its own
// file (anthropic.go, openai.go, etc.) and its own emit function. The core types
// (ToolDef, Property) are provider-neutral; the emit functions translate to the
// provider's wire format.
//
// JSON Schema target: draft-07. This is the most universally supported version
// and is what the Anthropic SDK currently accepts as tool input_schema.
//
// Description length target: 200-500 words per tool. Priority when trimming:
// spec.description > spec.behavior > first example > first anti-pattern >
// additional examples > additional anti-patterns.
package toolspec

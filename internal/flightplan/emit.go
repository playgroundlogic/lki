package flightplan

import (
	"bytes"
	"encoding/json"
	"fmt"

	"gopkg.in/yaml.v3"
)

// EmitFormat specifies the output format for cast plan emission.
type EmitFormat int

const (
	EmitYAML EmitFormat = iota // default
	EmitJSON
)

// EmitCastPlan renders a CastPlan to bytes in the specified format.
// Output is deterministic for the same input (modulo CompiledFrom.CompiledAt).
func EmitCastPlan(plan *CastPlan, format EmitFormat) ([]byte, error) {
	switch format {
	case EmitJSON:
		return emitJSON(plan)
	default:
		return emitYAML(plan)
	}
}

func emitYAML(plan *CastPlan) ([]byte, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(plan); err != nil {
		return nil, fmt.Errorf("encode cast plan as YAML: %w", err)
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("close yaml encoder: %w", err)
	}
	return buf.Bytes(), nil
}

func emitJSON(plan *CastPlan) ([]byte, error) {
	data, err := json.MarshalIndent(plan, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode cast plan as JSON: %w", err)
	}
	return append(data, '\n'), nil
}

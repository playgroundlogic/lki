package resolver

import (
	"fmt"
	"strings"

	"github.com/playgroundlogic/lki/internal/spec"
)

// ExampleResult is the outcome of resolving one Chapter 13 example.
type ExampleResult struct {
	// Tool is the implementation the example was compared against.
	Tool string
	// Got is the command the resolver produced for that implementation.
	Got string
	// Want is the example's expected_command.
	Want string
	// Match reports whether Got and Want have the same token sequence.
	Match bool
}

// ResolveExample resolves an example's intent parameters through each of
// the spec's implementations and compares the result with its
// expected_command. Defaults are applied as in ValidateParameters.
//
// Commands are compared as quote-aware token sequences, so differences in
// whitespace between tokens (for example the double spaces left by empty
// flags) do not count. The comparison does not execute anything.
//
// The result names the implementation that matched. If none matched, it
// names the implementation whose command name equals the first token of
// expected_command (or the first implementation).
func ResolveExample(s *spec.Spec, ex spec.Example) (ExampleResult, error) {
	if len(s.Spec.Implementation) == 0 {
		return ExampleResult{}, fmt.Errorf("spec has no implementations")
	}
	want := strings.TrimSpace(ex.ExpectedCommand)
	wantTokens := BuildArgv(want)

	var fallback *ExampleResult
	for i := range s.Spec.Implementation {
		impl := &s.Spec.Implementation[i]
		params := make(map[string]any, len(ex.Intent))
		for k, v := range ex.Intent {
			params[k] = v
		}
		applyDefaults(s, params)

		got, err := InterpolateTemplate(s, impl, params)
		if err != nil {
			got = "error: " + err.Error()
		}
		got = strings.TrimSpace(got)
		r := ExampleResult{Tool: impl.Tool, Got: got, Want: want,
			Match: err == nil && equalTokens(BuildArgv(got), wantTokens)}
		if r.Match {
			return r, nil
		}
		if fallback == nil || (len(wantTokens) > 0 && firstToken(got) == wantTokens[0]) {
			rc := r
			fallback = &rc
		}
	}
	return *fallback, nil
}

// applyDefaults fills absent parameters with their declared defaults.
func applyDefaults(s *spec.Spec, params map[string]any) {
	for _, p := range s.Spec.Signature.Inputs {
		if v, ok := params[p.Name]; (!ok || v == nil) && p.Default != nil {
			params[p.Name] = p.Default
		}
	}
}

func firstToken(cmd string) string {
	if t := BuildArgv(cmd); len(t) > 0 {
		return t[0]
	}
	return ""
}

func equalTokens(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

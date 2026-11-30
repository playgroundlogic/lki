package resolver_test

import (
	"testing"

	"github.com/playgroundlogic/lki/internal/resolver"
)

// Tests for #97: ordered comparisons, precedence, and errors for forms
// the evaluator cannot read.

func TestEvalExpression_Table(t *testing.T) {
	params := map[string]any{
		"zero": 0, "two": int64(2), "f": 1.5, "s": "5", "word": "abc",
		"yes": true, "no": false, "mode": "replace",
	}
	cases := []struct {
		expr string
		want bool
	}{
		{"zero > 0", false},
		{"two > 0", true},
		{"s > 4", true},
		{"f >= 1.5", true},
		{"f < 1.5", false},
		{"two <= 2", true},
		{"zero < 1", true},
		{"two == 2.0", true},
		{"two != 2", false},
		{"mode == replace", true},
		{`mode == "replace"`, true},
		{"mode != append", true},
		{"yes == true and mode == replace", true},
		{"yes == true and no == true", false},
		// or binds looser than and: false or (true and true)
		{"no == true or yes == true and mode == replace", true},
		// and binds tighter: (true and false) or false
		{"yes == true and no == true or zero > 0", false},
		{"not zero > 0", true},
		{"missing is null", true},
		{"mode is not null", true},
		{"yes", true},
		{"true", true},
		{"false", false},
	}
	for _, c := range cases {
		got, err := resolver.EvalExpressionExported(c.expr, params)
		if err != nil {
			t.Errorf("%q: unexpected error %v", c.expr, err)
			continue
		}
		if got != c.want {
			t.Errorf("%q = %v, want %v", c.expr, got, c.want)
		}
	}
}

func TestEvalExpression_UnsupportedFormsError(t *testing.T) {
	params := map[string]any{"word": "abc", "n": 3}
	for _, expr := range []string{
		"word > 1", // ordered comparison on a non-number
		"n ~= 3",   // unknown operator
		"n.between(1, 5)",
		"",
	} {
		if _, err := resolver.EvalExpressionExported(expr, params); err == nil {
			t.Errorf("%q: expected an error", expr)
		}
	}
}

func TestInterpolateTemplate_ContextFlagOmittedAtZero(t *testing.T) {
	s := loadSpec(t, "grep_files")
	cmd, err := resolver.InterpolateTemplate(s, &s.Spec.Implementation[0], map[string]any{
		"pattern": "x", "paths": []string{"./src"}, "pattern_type": "fixed",
		"case_insensitive": false, "recursive": true, "context_lines": 0,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, tok := range resolverTokens(cmd) {
		if tok == "--context" {
			t.Errorf("context_lines: 0 still produced --context: %q", cmd)
		}
	}
}

func resolverTokens(cmd string) []string { return resolver.BuildArgv(cmd) }

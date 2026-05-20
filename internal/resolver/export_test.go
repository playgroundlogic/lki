// export_test.go exposes internal functions for testing.
package resolver

// InterpolateStringExported wraps the internal interpolateString function for tests.
func InterpolateStringExported(s string, params map[string]any) (string, error) {
	return interpolateString(s, params)
}

// EvalExpressionExported wraps the internal evalExpression function for tests.
func EvalExpressionExported(expr string, params map[string]any) (bool, error) {
	return evalExpression(expr, params)
}

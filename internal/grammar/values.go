package grammar

import (
	"fmt"
	"math"
	"strconv"
)

// Quantity is a Duration or Bytes value in base units: seconds or bytes.
type Quantity struct {
	Family string // "Duration" | "Bytes"
	Base   float64
}

type unit struct {
	family string
	scale  float64
}

var unitScale = map[string]unit{
	"ms": {"Duration", 0.001}, "s": {"Duration", 1}, "m": {"Duration", 60}, "h": {"Duration", 3600},
	"B": {"Bytes", 1}, "KB": {"Bytes", 1e3}, "MB": {"Bytes", 1e6}, "GB": {"Bytes", 1e9}, "TB": {"Bytes", 1e12},
	"KiB": {"Bytes", 1 << 10}, "MiB": {"Bytes", 1 << 20}, "GiB": {"Bytes", 1 << 30}, "TiB": {"Bytes", 1 << 40},
}

// ParseQuantity parses a literal such as "30s", "500ms" or "10MB".
func ParseQuantity(s string) (Quantity, error) {
	i := 0
	if i < len(s) && s[i] == '-' {
		i++
	}
	for i < len(s) && (isDigit(s[i]) || s[i] == '.') {
		i++
	}
	if i == 0 || i == len(s) {
		return Quantity{}, fmt.Errorf("%q is not a quantity", s)
	}
	n, err := strconv.ParseFloat(s[:i], 64)
	if err != nil {
		return Quantity{}, fmt.Errorf("%q is not a quantity", s)
	}
	u, ok := unitScale[s[i:]]
	if !ok {
		return Quantity{}, fmt.Errorf("%q has an unknown unit", s)
	}
	return Quantity{Family: u.family, Base: n * u.scale}, nil
}

// number normalizes Go numeric values from YAML, JSON or callers.
func number(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int8:
		return float64(n), true
	case int16:
		return float64(n), true
	case int32:
		return float64(n), true
	case int64:
		return float64(n), true
	case uint:
		return float64(n), true
	case uint8:
		return float64(n), true
	case uint16:
		return float64(n), true
	case uint32:
		return float64(n), true
	case uint64:
		return float64(n), true
	case float32:
		return float64(n), true
	case float64:
		if math.IsNaN(n) {
			return 0, false
		}
		return n, true
	}
	return 0, false
}

// String renders a value the way interpolation substitutes it: strings
// as-is, numbers without trailing zeros, booleans as true/false.
func String(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case Quantity:
		return strconv.FormatFloat(x.Base, 'f', -1, 64)
	}
	if n, ok := number(v); ok {
		return strconv.FormatFloat(n, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}

// asList returns v as a list, if it is one.
func asList(v any) ([]any, bool) {
	switch l := v.(type) {
	case []any:
		return l, true
	case []string:
		out := make([]any, len(l))
		for i, s := range l {
			out[i] = s
		}
		return out, true
	}
	return nil, false
}

// Modifiers is the closed v0.3 render-modifier vocabulary.
var Modifiers = map[string]bool{
	"shell_quoted": true, "shell_quoted_double": true, "url_encoded": true, "json_escaped": true,
	"yaml_quoted": true, "base64": true, "hex": true, "regex_escaped": true, "null_to_empty": true,
}

// QuotingModifiers are the modifiers that quote for a shell; the
// execution mode decides whether they are permitted.
var QuotingModifiers = map[string]bool{"shell_quoted": true, "shell_quoted_double": true}

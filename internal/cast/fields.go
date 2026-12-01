package cast

import (
	"github.com/playgroundlogic/lki/internal/semantics"
)

// fieldEvaluator evaluates a capability declaration's required_if and
// interpolated fields for one stoop.
type fieldEvaluator interface {
	required(expr string) bool
	interp(field string) string
	paths(field any) ([]string, error)
	// failure is the first evaluation error, if any (format 0.3 only).
	failure() error
}

// v02Fields is the frozen format 0.2 behavior.
type v02Fields struct{ input map[string]any }

func (f v02Fields) required(expr string) bool         { return evalRequiredIf(expr, f.input) }
func (f v02Fields) interp(field string) string        { return resolveInterp(field, f.input) }
func (f v02Fields) paths(field any) ([]string, error) { return resolveFilePaths(field, f.input), nil }
func (f v02Fields) failure() error                    { return nil }

// v03Fields evaluates with internal/semantics. required_if fails closed;
// an interpolation that can't be resolved rejects the request.
type v03Fields struct {
	spec  *semantics.Spec
	input map[string]any
	err   error
}

func (f *v03Fields) required(expr string) bool { return f.spec.Required(expr, f.input) }

func (f *v03Fields) interp(field string) string {
	if field == "" {
		return ""
	}
	s, err := f.spec.Interpolate(field, f.input)
	if err != nil && f.err == nil {
		f.err = rejectRequest("%v", err)
	}
	return s
}

func (f *v03Fields) paths(field any) ([]string, error) {
	p, err := f.spec.Paths(field, f.input)
	if err != nil {
		return nil, rejectRequest("%v", err)
	}
	return p, nil
}

func (f *v03Fields) failure() error { return f.err }

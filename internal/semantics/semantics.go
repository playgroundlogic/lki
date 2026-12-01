// Package semantics compiles a format 0.3 spec's expressions and
// templates with internal/grammar and evaluates them against stoop
// parameters (#152, design/v0.3-grammar.md). Format 0.2 specs never reach
// this package; their code paths are frozen.
package semantics

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/playgroundlogic/lki/internal/grammar"
	"github.com/playgroundlogic/lki/internal/spec"
	"github.com/playgroundlogic/lki/internal/types"
)

// Spec is a compiled format 0.3 spec: every capability-field template and
// required_if expression parsed and type-checked once.
type Spec struct {
	S     *spec.Spec
	Env   types.Env
	types map[string]grammar.Type // parameter name → static type
	exprs map[string]*grammar.Expression
	tmpls map[string]*grammar.Template
}

// Compile parses and checks every capability field of s against the
// registry. Any error is a spec error.
func Compile(s *spec.Spec, reg *types.Registry) (*Spec, error) {
	c := &Spec{S: s, types: map[string]grammar.Type{}, exprs: map[string]*grammar.Expression{}, tmpls: map[string]*grammar.Template{}}
	for _, p := range s.Spec.Signature.Inputs {
		t, err := grammar.ParseType(p.Type)
		if err != nil {
			// Unions and other forms the checker can't reason about are
			// still usable as values; checks involving them pass.
			t = grammar.TAny
		}
		if grammar.IsKeyword(p.Name) {
			return nil, fmt.Errorf("parameter %q is a reserved word of the expression grammar", p.Name)
		}
		c.types[p.Name] = t
	}
	c.Env = types.Env{Registry: reg, Params: c.types}

	cp := s.Spec.Capability
	var errs []string
	expr := func(where, src string) {
		if src == "" {
			return
		}
		if err := c.addExpr(src); err != nil {
			errs = append(errs, fmt.Sprintf("%s: required_if %q: %v", where, src, err))
		}
	}
	tmpl := func(where, src string) {
		if src == "" {
			return
		}
		if err := c.addTemplate(src); err != nil {
			errs = append(errs, fmt.Sprintf("%s: %q: %v", where, src, err))
		}
	}
	for i, n := range cp.Network {
		w := fmt.Sprintf("capability.network[%d]", i)
		expr(w, n.RequiredIf)
		tmpl(w+".host", n.Host)
		tmpl(w+".port", stringOf(n.Port))
		tmpl(w+".protocol", n.Protocol)
	}
	for i, f := range cp.Filesystem {
		w := fmt.Sprintf("capability.filesystem[%d]", i)
		expr(w, f.RequiredIf)
		for _, p := range pathTemplates(f.Paths) {
			tmpl(w+".paths", p)
		}
	}
	for i, p := range cp.Process {
		expr(fmt.Sprintf("capability.process[%d]", i), p.RequiredIf)
	}
	for i, sm := range cp.StateMutation {
		w := fmt.Sprintf("capability.state_mutation[%d]", i)
		expr(w, sm.RequiredIf)
		tmpl(w+".resource_identifier", sm.ResourceIdentifier)
	}
	if len(errs) > 0 {
		return nil, fmt.Errorf("%s@%s: %s", s.Spec.Intent, s.Spec.IntentVersion, strings.Join(errs, "; "))
	}
	return c, nil
}

func (c *Spec) addExpr(src string) error {
	if _, ok := c.exprs[src]; ok {
		return nil
	}
	e, err := grammar.ParseExpr(src)
	if err != nil {
		return err
	}
	if err := grammar.CheckExpr(e, c.Env); err != nil {
		return err
	}
	c.exprs[src] = e
	return nil
}

func (c *Spec) addTemplate(src string) error {
	if _, ok := c.tmpls[src]; ok {
		return nil
	}
	t, err := grammar.ParseTemplate(src)
	if err != nil {
		return err
	}
	if err := grammar.CheckTemplate(t, c.Env); err != nil {
		return err
	}
	c.tmpls[src] = t
	return nil
}

func stringOf(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	}
	return fmt.Sprint(v)
}

func pathTemplates(field any) []string {
	switch v := field.(type) {
	case string:
		return []string{v}
	case []any:
		var out []string
		for _, it := range v {
			if s, ok := it.(string); ok {
				out = append(out, s)
			}
		}
		return out
	case []string:
		return v
	}
	return nil
}

// Required evaluates a required_if expression. It fails closed: an
// evaluation error makes the capability required, so its policy query
// runs (design/v0.3-grammar.md §3).
func (c *Spec) Required(src string, params map[string]any) bool {
	e, ok := c.exprs[src]
	if !ok {
		return true
	}
	v, err := grammar.Eval(e, c.Values(params))
	return err != nil || v
}

// Interpolate renders a scalar capability field. A list value is an error
// here; capability paths go through Paths.
func (c *Spec) Interpolate(src string, params map[string]any) (string, error) {
	t, ok := c.tmpls[src]
	if !ok {
		return "", fmt.Errorf("template %q was not compiled", src)
	}
	pieces, err := grammar.Render(t, c.Values(params))
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, p := range pieces {
		if !p.IsValue {
			b.WriteString(p.Literal)
			continue
		}
		if !p.Found || p.Value == nil {
			return "", fmt.Errorf("%s has no value", p.Ref)
		}
		if l, ok := p.Value.([]any); ok {
			if p.Separator == nil {
				return "", fmt.Errorf("%s is a list; write {%s[sep]}", p.Ref, p.Ref)
			}
			parts := make([]string, len(l))
			for i, it := range l {
				parts[i] = grammar.String(it)
			}
			b.WriteString(strings.Join(parts, *p.Separator))
			continue
		}
		b.WriteString(grammar.String(p.Value))
	}
	return b.String(), nil
}

// Paths resolves a capability's paths field to concrete paths. An entry
// whose only list-valued placeholder names a list parameter yields one
// path per element (partial interpolation applies to each).
func (c *Spec) Paths(field any, params map[string]any) ([]string, error) {
	var out []string
	for _, src := range pathTemplates(field) {
		t, ok := c.tmpls[src]
		if !ok {
			return nil, fmt.Errorf("template %q was not compiled", src)
		}
		vals := c.Values(params)
		pieces, err := grammar.Render(t, vals)
		if err != nil {
			return nil, err
		}
		listAt := -1
		for i, p := range pieces {
			if !p.IsValue {
				continue
			}
			if !p.Found || p.Value == nil {
				return nil, fmt.Errorf("%s has no value", p.Ref)
			}
			if _, isList := p.Value.([]any); isList {
				if listAt >= 0 {
					return nil, fmt.Errorf("%q expands two lists", src)
				}
				listAt = i
			}
		}
		join := func(elem any) string {
			var b strings.Builder
			for i, p := range pieces {
				switch {
				case !p.IsValue:
					b.WriteString(p.Literal)
				case i == listAt:
					b.WriteString(grammar.String(elem))
				default:
					b.WriteString(grammar.String(p.Value))
				}
			}
			return b.String()
		}
		if listAt < 0 {
			out = append(out, join(nil))
			continue
		}
		for _, elem := range pieces[listAt].Value.([]any) {
			out = append(out, join(elem))
		}
	}
	return out, nil
}

// Values binds stoop parameters for evaluation, converting by declared
// type: Duration and Bytes become quantities; lists become []any.
func (c *Spec) Values(params map[string]any) grammar.Values {
	return values{spec: c, params: params}
}

type values struct {
	spec   *Spec
	params map[string]any
}

func (v values) Resolve(ref *grammar.Ref, args [][]any) (any, bool, error) {
	raw, ok := v.params[ref.Root]
	if !ok || raw == nil {
		return nil, false, nil
	}
	t := v.spec.types[ref.Root]
	cur, err := typed(raw, t)
	if err != nil {
		return nil, false, fmt.Errorf("%s: %w", ref.Root, err)
	}
	for i, st := range ref.Steps {
		cur, t, err = member(cur, t, st.Name, args[i])
		if err != nil {
			return nil, false, err
		}
	}
	return cur, true, nil
}

// typed converts a raw parameter to its runtime form, and rejects a value
// that doesn't fit its declared type, so evaluation fails closed rather
// than comparing mismatched values.
func typed(raw any, t grammar.Type) (any, error) {
	switch t.Kind {
	case grammar.KBool:
		if _, ok := raw.(bool); !ok {
			return nil, fmt.Errorf("%v is not a bool", raw)
		}
		return raw, nil
	case grammar.KInt:
		if n, ok := toFloat(raw); ok && n == float64(int64(n)) {
			return int64(n), nil
		}
		return nil, fmt.Errorf("%v is not an int", raw)
	case grammar.KString, grammar.KNamed:
		if _, ok := raw.(string); !ok {
			return nil, fmt.Errorf("%v is not a string", raw)
		}
		return raw, nil
	case grammar.KEnum:
		s, ok := raw.(string)
		if !ok {
			return nil, fmt.Errorf("%v is not one of %v", raw, t.Members)
		}
		for _, m := range t.Members {
			if m == s {
				return s, nil
			}
		}
		return nil, fmt.Errorf("%q is not one of %v", s, t.Members)
	case grammar.KQuantity:
		switch x := raw.(type) {
		case string:
			return grammar.ParseQuantity(x)
		case grammar.Quantity:
			return x, nil
		}
		if n, ok := toFloat(raw); ok {
			if t.Name == "Duration" {
				return grammar.Quantity{Family: "Duration", Base: n}, nil
			}
			return grammar.Quantity{Family: "Bytes", Base: n}, nil
		}
		return nil, fmt.Errorf("%v is not a %s", raw, t.Name)
	case grammar.KList:
		switch x := raw.(type) {
		case []any:
			return x, nil
		case []string:
			out := make([]any, len(x))
			for i, s := range x {
				out[i] = s
			}
			return out, nil
		}
		return nil, fmt.Errorf("%v is not a list", raw)
	}
	return raw, nil
}

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case float64:
		return n, true
	}
	return 0, false
}

// member applies one attribute or method step to a runtime value.
// Observed attributes on parameters (any_is_directory) read the
// filesystem; the rest are computed from the value.
func member(v any, t grammar.Type, name string, args []any) (any, grammar.Type, error) {
	switch t.Kind {
	case grammar.KList:
		l, _ := v.([]any)
		switch name {
		case "length":
			return int64(len(l)), grammar.TInt, nil
		case "all_within":
			if len(args) != 1 {
				return nil, t, fmt.Errorf("all_within takes one argument")
			}
			base := filepath.Clean(grammar.String(args[0]))
			for _, it := range l {
				p := filepath.Clean(grammar.String(it))
				if p != base && !strings.HasPrefix(p, base+string(filepath.Separator)) {
					return false, grammar.TBool, nil
				}
			}
			return true, grammar.TBool, nil
		case "any_is_directory":
			for _, it := range l {
				if info, err := os.Stat(grammar.String(it)); err == nil && info.IsDir() {
					return true, grammar.TBool, nil
				}
			}
			return false, grammar.TBool, nil
		}
	case grammar.KString, grammar.KMap:
		if name == "length" {
			switch x := v.(type) {
			case string:
				return int64(len(x)), grammar.TInt, nil
			case map[string]any:
				return int64(len(x)), grammar.TInt, nil
			}
		}
	case grammar.KQuantity:
		q, _ := v.(grammar.Quantity)
		switch name {
		case "seconds":
			return int64(q.Base), grammar.TInt, nil
		case "bytes":
			return int64(q.Base), grammar.TInt, nil
		}
	case grammar.KNamed:
		s := grammar.String(v)
		switch t.Name {
		case "FilePath":
			switch name {
			case "parent":
				return filepath.Dir(s), t, nil
			case "basename":
				return filepath.Base(s), grammar.TString, nil
			case "canonical":
				return filepath.Clean(s), grammar.TString, nil
			case "extension":
				return filepath.Ext(s), grammar.TString, nil
			case "is_absolute":
				return filepath.IsAbs(s), grammar.TBool, nil
			case "is_vcs_metadata":
				for _, part := range strings.Split(filepath.ToSlash(filepath.Clean(s)), "/") {
					if part == ".git" {
						return true, grammar.TBool, nil
					}
				}
				return false, grammar.TBool, nil
			}
		case "URL":
			switch name {
			case "host", "scheme":
				return spec.URLAttribute(s, name), grammar.TString, nil
			case "port":
				n, err := strconv.Atoi(spec.URLAttribute(s, "port"))
				if err != nil {
					return nil, t, fmt.Errorf("%q has no port", s)
				}
				return int64(n), grammar.TInt, nil
			}
		}
	}
	return nil, t, fmt.Errorf("%s has no runtime value for %s", t, name)
}

var cache sync.Map // *spec.Spec → *Spec

// For returns the compiled form of s, compiling it on first use.
func For(s *spec.Spec, reg *types.Registry) (*Spec, error) {
	if c, ok := cache.Load(s); ok {
		return c.(*Spec), nil
	}
	c, err := Compile(s, reg)
	if err != nil {
		return nil, err
	}
	cache.Store(s, c)
	return c, nil
}

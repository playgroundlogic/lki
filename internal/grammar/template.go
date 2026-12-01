package grammar

import (
	"strings"
)

// Template is a parsed interpolation template (design/v0.3-grammar.md §4).
type Template struct {
	Src   string
	Parts []Part
}

// Part is literal text or a placeholder.
type Part struct {
	Text        string       // literal text, with {{ and }} already unescaped
	Placeholder *Placeholder // nil for text
	Offset      int
}

// Placeholder is "{ref[sep]|mod|mod}".
type Placeholder struct {
	Ref       *Ref
	Separator *string // nil when no [sep] was written
	Modifiers []string
	Offset    int
}

// ParseTemplate parses an interpolation template. Every placeholder must
// be well formed; a lone } is an error; {{ and }} are literal braces.
func ParseTemplate(src string) (*Template, error) {
	t := &Template{Src: src}
	var text strings.Builder
	textStart := 0
	flush := func() {
		if text.Len() > 0 {
			t.Parts = append(t.Parts, Part{Text: text.String(), Offset: textStart})
			text.Reset()
		}
	}
	for i := 0; i < len(src); {
		switch {
		case strings.HasPrefix(src[i:], "{{"):
			if text.Len() == 0 {
				textStart = i
			}
			text.WriteByte('{')
			i += 2
		case strings.HasPrefix(src[i:], "}}"):
			if text.Len() == 0 {
				textStart = i
			}
			text.WriteByte('}')
			i += 2
		case src[i] == '}':
			return nil, errAt(src, i, "unmatched } (write }} for a literal brace)")
		case src[i] == '{':
			end := strings.IndexByte(src[i+1:], '}')
			if end < 0 {
				return nil, errAt(src, i, "unterminated placeholder")
			}
			body := src[i+1 : i+1+end]
			if strings.ContainsRune(body, '{') {
				return nil, errAt(src, i, "nested placeholders are not supported")
			}
			ph, err := parsePlaceholder(src, i, body)
			if err != nil {
				return nil, err
			}
			flush()
			t.Parts = append(t.Parts, Part{Placeholder: ph, Offset: i})
			i += end + 2
		default:
			if text.Len() == 0 {
				textStart = i
			}
			text.WriteByte(src[i])
			i++
		}
	}
	flush()
	return t, nil
}

// parsePlaceholder parses the body between { and } at offset start.
func parsePlaceholder(src string, start int, body string) (*Placeholder, error) {
	ph := &Placeholder{Offset: start}
	refEnd := len(body)
	// The reference runs until "[" (a separator) or "|" (modifiers),
	// ignoring those inside method-argument parentheses.
	depth := 0
	for i := 0; i < len(body); i++ {
		switch body[i] {
		case '(':
			depth++
		case ')':
			depth--
		case '[', '|':
			if depth == 0 && refEnd == len(body) {
				refEnd = i
			}
		}
	}
	refSrc := strings.TrimSpace(body[:refEnd])
	if refSrc == "" {
		return nil, errAt(src, start, "empty placeholder")
	}
	ref, err := ParseRef(refSrc)
	if err != nil {
		if e, ok := err.(*Error); ok {
			return nil, errAt(src, start+1+e.Pos.Offset, "%s", e.Msg)
		}
		return nil, errAt(src, start, "%v", err)
	}
	ref.Offset = start + 1
	ph.Ref = ref
	rest := body[refEnd:]
	if strings.HasPrefix(rest, "[") {
		close := strings.IndexByte(rest, ']')
		if close < 0 {
			return nil, errAt(src, start+1+refEnd, "unterminated list separator")
		}
		sep := rest[1:close]
		ph.Separator = &sep
		rest = rest[close+1:]
	}
	for rest != "" {
		if !strings.HasPrefix(rest, "|") {
			return nil, errAt(src, start+1+len(body)-len(rest), "unexpected %q in placeholder", rest)
		}
		rest = rest[1:]
		name := rest
		if i := strings.IndexByte(rest, '|'); i >= 0 {
			name, rest = rest[:i], rest[i:]
		} else {
			rest = ""
		}
		name = strings.TrimSpace(name)
		if name == "" {
			return nil, errAt(src, start, "empty modifier")
		}
		ph.Modifiers = append(ph.Modifiers, name)
	}
	return ph, nil
}

// CheckTemplate checks every placeholder: its reference resolves, a
// separator is used only on a list, and every modifier is known.
func CheckTemplate(t *Template, env Env) error {
	c := &checker{src: t.Src, env: env}
	for _, p := range t.Parts {
		ph := p.Placeholder
		if ph == nil {
			continue
		}
		typ, err := c.ref(ph.Ref)
		if err != nil {
			return err
		}
		if ph.Separator != nil && typ.Kind != KList && typ.Kind != KAny {
			return errAt(t.Src, ph.Offset, "{%s[…]} needs a list, %s is %s", ph.Ref, ph.Ref, typ)
		}
		for _, m := range ph.Modifiers {
			if !Modifiers[m] {
				return errAt(t.Src, ph.Offset, "unknown modifier %q", m)
			}
		}
	}
	return nil
}

// Piece is one rendered part of a template: literal syntax, or a bound
// value with the separator and modifiers its placeholder declared. The
// execution layer turns pieces into argv elements or a shell script.
type Piece struct {
	Literal   string
	IsValue   bool
	Value     any // resolved value (nil when the parameter is absent)
	Found     bool
	Ref       *Ref
	Separator *string
	Modifiers []string
}

// Render resolves every placeholder. It does not join, quote or transform
// values; that depends on the execution mode.
func Render(t *Template, vals Values) ([]Piece, error) {
	ev := &evaluator{src: t.Src, vals: vals}
	out := make([]Piece, 0, len(t.Parts))
	for _, p := range t.Parts {
		if p.Placeholder == nil {
			out = append(out, Piece{Literal: p.Text})
			continue
		}
		ph := p.Placeholder
		v, found, err := ev.ref(ph.Ref)
		if err != nil {
			return nil, err
		}
		out = append(out, Piece{IsValue: true, Value: v, Found: found, Ref: ph.Ref, Separator: ph.Separator, Modifiers: ph.Modifiers})
	}
	return out, nil
}

// Refs returns the template's placeholder references, in order.
func (t *Template) Refs() []*Ref {
	var out []*Ref
	for _, p := range t.Parts {
		if p.Placeholder != nil {
			out = append(out, p.Placeholder.Ref)
		}
	}
	return out
}

// Refs returns every reference in an expression, in source order,
// including method arguments.
func (e *Expression) Refs() []*Ref {
	var out []*Ref
	var walk func(Expr)
	walk = func(n Expr) {
		switch x := n.(type) {
		case *Group:
			walk(x.X)
		case *Ref:
			out = append(out, x)
			for _, st := range x.Steps {
				for _, a := range st.Args {
					walk(a)
				}
			}
		case *Unary:
			walk(x.X)
		case *Binary:
			walk(x.L)
			walk(x.R)
		case *Compare:
			walk(x.L)
			walk(x.R)
		case *IsNull:
			walk(x.X)
		case *ListLit:
			for _, e := range x.Elems {
				walk(e)
			}
		}
	}
	walk(e.Root)
	return out
}

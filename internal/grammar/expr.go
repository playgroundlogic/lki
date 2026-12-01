package grammar

import (
	"strconv"
)

// Expr is a parsed expression node.
type Expr interface{ pos() int }

// Step is one ".name" or ".name(args)" after a reference's root.
type Step struct {
	Name   string
	Args   []Expr // nil for an attribute; non-nil (possibly empty) for a method call
	IsCall bool
	Offset int
}

// Ref is a parameter reference: root, then attribute or method steps.
type Ref struct {
	Root   string
	Steps  []Step
	Offset int
	// EnumLiteral is set by Check when a bare identifier is a member of
	// the enum it is compared with. Eval then treats it as that string.
	EnumLiteral bool
}

// Lit is a literal: bool, int64, string, nil, Quantity or []Expr (a list).
type Lit struct {
	Value  any
	Offset int
}

// ListLit is a list literal.
type ListLit struct {
	Elems  []Expr
	Offset int
}

// Unary is "not X".
type Unary struct {
	X      Expr
	Offset int
}

// Binary is a boolean connective: "and", "or", "implies".
type Binary struct {
	Op     string
	L, R   Expr
	Offset int
}

// Compare is a comparison: == != < <= > >= in contains starts_with ends_with matches.
type Compare struct {
	Op     string
	L, R   Expr
	Offset int
}

// IsNull is "X is null" or "X is not null".
type IsNull struct {
	X      Expr
	Not    bool
	Offset int
}

// Group is a parenthesized expression; kept so positions stay exact.
type Group struct {
	X      Expr
	Offset int
}

func (r *Ref) pos() int     { return r.Offset }
func (l *Lit) pos() int     { return l.Offset }
func (l *ListLit) pos() int { return l.Offset }
func (u *Unary) pos() int   { return u.Offset }
func (b *Binary) pos() int  { return b.Offset }
func (c *Compare) pos() int { return c.Offset }
func (n *IsNull) pos() int  { return n.Offset }
func (g *Group) pos() int   { return g.Offset }

// Expression is a parsed expression with its source, for error positions.
type Expression struct {
	Src  string
	Root Expr
}

type parser struct {
	src  string
	toks []token
	i    int
}

func (p *parser) peek() token { return p.toks[p.i] }
func (p *parser) next() token {
	t := p.toks[p.i]
	if t.kind != tEOF {
		p.i++
	}
	return t
}
func (p *parser) isKeyword(word string) bool {
	t := p.peek()
	return t.kind == tIdent && t.text == word
}
func (p *parser) errf(t token, format string, args ...any) *Error {
	return errAt(p.src, t.pos, format, args...)
}

// ParseExpr parses an expression (design/v0.3-grammar.md §3).
func ParseExpr(src string) (*Expression, error) {
	toks, err := lex(src)
	if err != nil {
		return nil, err
	}
	p := &parser{src: src, toks: toks}
	e, err := p.implication()
	if err != nil {
		return nil, err
	}
	if t := p.peek(); t.kind != tEOF {
		return nil, p.errf(t, "unexpected %q", t.text)
	}
	return &Expression{Src: src, Root: e}, nil
}

func (p *parser) implication() (Expr, error) {
	l, err := p.disjunction()
	if err != nil {
		return nil, err
	}
	if p.isKeyword("implies") {
		t := p.next()
		r, err := p.disjunction()
		if err != nil {
			return nil, err
		}
		if p.isKeyword("implies") {
			return nil, p.errf(p.peek(), "implies does not chain; add parentheses")
		}
		return &Binary{Op: "implies", L: l, R: r, Offset: t.pos}, nil
	}
	return l, nil
}

func (p *parser) disjunction() (Expr, error) {
	l, err := p.conjunction()
	if err != nil {
		return nil, err
	}
	for p.isKeyword("or") {
		t := p.next()
		r, err := p.conjunction()
		if err != nil {
			return nil, err
		}
		l = &Binary{Op: "or", L: l, R: r, Offset: t.pos}
	}
	return l, nil
}

func (p *parser) conjunction() (Expr, error) {
	l, err := p.negation()
	if err != nil {
		return nil, err
	}
	for p.isKeyword("and") {
		t := p.next()
		r, err := p.negation()
		if err != nil {
			return nil, err
		}
		l = &Binary{Op: "and", L: l, R: r, Offset: t.pos}
	}
	return l, nil
}

func (p *parser) negation() (Expr, error) {
	if p.isKeyword("not") {
		t := p.next()
		x, err := p.negation()
		if err != nil {
			return nil, err
		}
		return &Unary{X: x, Offset: t.pos}, nil
	}
	return p.predicate()
}

var wordComparisons = map[string]bool{"in": true, "contains": true, "starts_with": true, "ends_with": true, "matches": true}

func (p *parser) predicate() (Expr, error) {
	l, err := p.operand()
	if err != nil {
		return nil, err
	}
	t := p.peek()
	switch {
	case t.kind == tOp:
		p.next()
		r, err := p.operand()
		if err != nil {
			return nil, err
		}
		return &Compare{Op: t.text, L: l, R: r, Offset: t.pos}, nil
	case t.kind == tIdent && t.text == "is":
		p.next()
		not := false
		if p.isKeyword("not") {
			p.next()
			not = true
		}
		if !p.isKeyword("null") {
			return nil, p.errf(p.peek(), "expected null after is")
		}
		p.next()
		return &IsNull{X: l, Not: not, Offset: t.pos}, nil
	case t.kind == tIdent && wordComparisons[t.text]:
		p.next()
		r, err := p.operand()
		if err != nil {
			return nil, err
		}
		if t.text == "matches" {
			if _, isRef := r.(*Ref); !isRef {
				if lit, ok := r.(*Lit); !ok || !isString(lit.Value) {
					return nil, p.errf(t, "matches takes a string literal or a Regex parameter")
				}
			}
		}
		return &Compare{Op: t.text, L: l, R: r, Offset: t.pos}, nil
	}
	return l, nil
}

func isString(v any) bool { _, ok := v.(string); return ok }

func (p *parser) operand() (Expr, error) {
	t := p.peek()
	switch t.kind {
	case tLParen:
		p.next()
		e, err := p.implication()
		if err != nil {
			return nil, err
		}
		if c := p.next(); c.kind != tRParen {
			return nil, p.errf(c, "expected )")
		}
		return &Group{X: e, Offset: t.pos}, nil
	case tLBrack:
		return p.list()
	case tInt:
		p.next()
		n, err := strconv.ParseInt(t.text, 10, 64)
		if err != nil {
			return nil, p.errf(t, "integer %s out of range", t.text)
		}
		return &Lit{Value: n, Offset: t.pos}, nil
	case tQuantity:
		p.next()
		q, err := ParseQuantity(t.text)
		if err != nil {
			return nil, p.errf(t, "%v", err)
		}
		return &Lit{Value: q, Offset: t.pos}, nil
	case tString:
		p.next()
		return &Lit{Value: t.text, Offset: t.pos}, nil
	case tIdent:
		switch t.text {
		case "true", "false":
			p.next()
			return &Lit{Value: t.text == "true", Offset: t.pos}, nil
		case "null":
			p.next()
			return &Lit{Value: nil, Offset: t.pos}, nil
		}
		if keywords[t.text] {
			return nil, p.errf(t, "unexpected keyword %q", t.text)
		}
		return p.reference()
	case tEOF:
		return nil, p.errf(t, "unexpected end of expression")
	}
	return nil, p.errf(t, "unexpected %q", t.text)
}

func (p *parser) list() (Expr, error) {
	open := p.next()
	l := &ListLit{Offset: open.pos}
	if p.peek().kind == tRBrack {
		p.next()
		return l, nil
	}
	for {
		e, err := p.operand()
		if err != nil {
			return nil, err
		}
		switch el := e.(type) {
		case *Lit:
		case *Ref:
			if len(el.Steps) > 0 {
				return nil, errAt(p.src, e.pos(), "list elements must be literals or enum members")
			}
		default:
			return nil, errAt(p.src, e.pos(), "list elements must be literals or enum members")
		}
		l.Elems = append(l.Elems, e)
		switch c := p.next(); c.kind {
		case tComma:
			continue
		case tRBrack:
			return l, nil
		default:
			return nil, p.errf(c, "expected , or ]")
		}
	}
}

func (p *parser) reference() (Expr, error) {
	root := p.next()
	r := &Ref{Root: root.text, Offset: root.pos}
	for p.peek().kind == tDot {
		p.next()
		name := p.next()
		if name.kind != tIdent || keywords[name.text] {
			return nil, p.errf(name, "expected an attribute or method name after .")
		}
		st := Step{Name: name.text, Offset: name.pos}
		if p.peek().kind == tLParen {
			p.next()
			st.IsCall = true
			st.Args = []Expr{}
			if p.peek().kind != tRParen {
				for {
					a, err := p.operand()
					if err != nil {
						return nil, err
					}
					st.Args = append(st.Args, a)
					if p.peek().kind == tComma {
						p.next()
						continue
					}
					break
				}
			}
			if c := p.next(); c.kind != tRParen {
				return nil, p.errf(c, "expected ) after method arguments")
			}
		}
		r.Steps = append(r.Steps, st)
	}
	return r, nil
}

// ParseRef parses a bare reference such as "path.parent" or
// "paths.all_within(repository_path)".
func ParseRef(src string) (*Ref, error) {
	toks, err := lex(src)
	if err != nil {
		return nil, err
	}
	p := &parser{src: src, toks: toks}
	if t := p.peek(); t.kind != tIdent || keywords[t.text] {
		return nil, p.errf(t, "expected a parameter name")
	}
	e, err := p.reference()
	if err != nil {
		return nil, err
	}
	if t := p.peek(); t.kind != tEOF {
		return nil, p.errf(t, "unexpected %q in reference", t.text)
	}
	return e.(*Ref), nil
}

// String renders a reference in source form.
func (r *Ref) String() string {
	s := r.Root
	for _, st := range r.Steps {
		s += "." + st.Name
		if st.IsCall {
			s += "(…)"
		}
	}
	return s
}

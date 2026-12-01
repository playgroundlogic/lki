package grammar

import (
	"fmt"
	"regexp"
	"strings"
)

// Values resolves references at evaluation time.
type Values interface {
	// Resolve returns the value of ref: the parameter's value, then each
	// attribute or method step applied. found is false when the parameter
	// is absent (null). args holds each call step's evaluated arguments,
	// in step order (nil for an attribute step).
	Resolve(ref *Ref, args [][]any) (v any, found bool, err error)
}

// Eval evaluates a checked expression. Any error is returned; callers
// fail closed (design/v0.3-grammar.md §3).
func Eval(e *Expression, vals Values) (bool, error) {
	ev := &evaluator{src: e.Src, vals: vals}
	v, err := ev.eval(e.Root)
	if err != nil {
		return false, err
	}
	b, ok := v.(bool)
	if !ok {
		return false, errAt(e.Src, e.Root.pos(), "expression produced %T, not bool", v)
	}
	return b, nil
}

type evaluator struct {
	src  string
	vals Values
}

func (ev *evaluator) err(n Expr, format string, args ...any) error {
	return errAt(ev.src, n.pos(), format, args...)
}

func (ev *evaluator) eval(n Expr) (any, error) {
	switch x := n.(type) {
	case *Group:
		return ev.eval(x.X)
	case *Lit:
		return x.Value, nil
	case *ListLit:
		out := make([]any, len(x.Elems))
		for i, e := range x.Elems {
			v, err := ev.eval(e)
			if err != nil {
				return nil, err
			}
			out[i] = v
		}
		return out, nil
	case *Ref:
		v, _, err := ev.ref(x)
		return v, err
	case *Unary:
		b, err := ev.boolean(x.X)
		if err != nil {
			return nil, err
		}
		return !b, nil
	case *Binary:
		l, err := ev.boolean(x.L)
		if err != nil {
			return nil, err
		}
		switch x.Op {
		case "and":
			if !l {
				return false, nil
			}
		case "or":
			if l {
				return true, nil
			}
		case "implies":
			if !l {
				return true, nil
			}
		}
		return ev.boolean(x.R)
	case *IsNull:
		r := x.X.(*Ref)
		v, found, err := ev.ref(r)
		if err != nil {
			return nil, err
		}
		isNull := !found || v == nil
		return isNull != x.Not, nil
	case *Compare:
		return ev.compare(x)
	}
	return nil, ev.err(n, "unsupported expression")
}

func (ev *evaluator) boolean(n Expr) (bool, error) {
	v, err := ev.eval(n)
	if err != nil {
		return false, err
	}
	b, ok := v.(bool)
	if !ok {
		return false, ev.err(n, "expected bool, got %T", v)
	}
	return b, nil
}

func (ev *evaluator) ref(r *Ref) (any, bool, error) {
	if r.EnumLiteral {
		return r.Root, true, nil
	}
	var args [][]any
	for _, st := range r.Steps {
		if !st.IsCall {
			args = append(args, nil)
			continue
		}
		vs := make([]any, len(st.Args))
		for i, a := range st.Args {
			v, err := ev.eval(a)
			if err != nil {
				return nil, false, err
			}
			vs[i] = v
		}
		args = append(args, vs)
	}
	v, found, err := ev.vals.Resolve(r, args)
	if err != nil {
		return nil, false, ev.err(r, "%s: %v", r, err)
	}
	return v, found, nil
}

func (ev *evaluator) compare(x *Compare) (any, error) {
	l, err := ev.eval(x.L)
	if err != nil {
		return nil, err
	}
	r, err := ev.eval(x.R)
	if err != nil {
		return nil, err
	}
	switch x.Op {
	case "==":
		return equal(l, r), nil
	case "!=":
		return !equal(l, r), nil
	case "<", "<=", ">", ">=":
		if l == nil || r == nil {
			return nil, ev.err(x, "%s on a null value", x.Op)
		}
		a, b, err := ordered(l, r)
		if err != nil {
			return nil, ev.err(x, "%v", err)
		}
		switch x.Op {
		case "<":
			return a < b, nil
		case "<=":
			return a <= b, nil
		case ">":
			return a > b, nil
		}
		return a >= b, nil
	case "in", "contains":
		list, item := r, l
		if x.Op == "contains" {
			list, item = l, r
		}
		elems, ok := asList(list)
		if !ok {
			return nil, ev.err(x, "%s needs a list, got %T", x.Op, list)
		}
		for _, e := range elems {
			if equal(item, e) {
				return true, nil
			}
		}
		return false, nil
	case "starts_with", "ends_with":
		ls, lok := l.(string)
		rs, rok := r.(string)
		if !lok || !rok {
			return nil, ev.err(x, "%s needs strings, got %T and %T", x.Op, l, r)
		}
		if x.Op == "starts_with" {
			return strings.HasPrefix(ls, rs), nil
		}
		return strings.HasSuffix(ls, rs), nil
	case "matches":
		ls, ok := l.(string)
		if !ok {
			return nil, ev.err(x.L, "matches needs a string, got %T", l)
		}
		pattern := String(r)
		re, err := regexp.CompilePOSIX(pattern)
		if err != nil {
			return nil, ev.err(x.R, "invalid extended POSIX regex %q: %v", pattern, err)
		}
		return re.MatchString(ls), nil
	}
	return nil, ev.err(x, "unknown operator %s", x.Op)
}

// equal compares two runtime values: numbers numerically, quantities in
// base units, strings and booleans exactly. A null equals only a null.
func equal(a, b any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if qa, ok := a.(Quantity); ok {
		qb, ok := b.(Quantity)
		return ok && qa.Family == qb.Family && qa.Base == qb.Base
	}
	if na, ok := number(a); ok {
		nb, ok := number(b)
		return ok && na == nb
	}
	switch x := a.(type) {
	case string:
		y, ok := b.(string)
		return ok && x == y
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	}
	return fmt.Sprint(a) == fmt.Sprint(b)
}

func ordered(a, b any) (float64, float64, error) {
	if qa, ok := a.(Quantity); ok {
		qb, ok := b.(Quantity)
		if !ok || qa.Family != qb.Family {
			return 0, 0, fmt.Errorf("cannot order %v and %v", a, b)
		}
		return qa.Base, qb.Base, nil
	}
	na, aok := number(a)
	nb, bok := number(b)
	if !aok || !bok {
		return 0, 0, fmt.Errorf("cannot order %T and %T", a, b)
	}
	return na, nb, nil
}

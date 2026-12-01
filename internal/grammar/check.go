package grammar

// CheckExpr type-checks an expression against env (design/v0.3-grammar.md
// §3). It must be boolean. Check marks bare identifiers that are enum
// members (Ref.EnumLiteral); Eval relies on that.
func CheckExpr(e *Expression, env Env) error {
	c := &checker{src: e.Src, env: env}
	t, err := c.expr(e.Root)
	if err != nil {
		return err
	}
	if t.Kind != KBool && t.Kind != KAny {
		return errAt(e.Src, e.Root.pos(), "expression is %s, not bool", t)
	}
	return nil
}

type checker struct {
	src string
	env Env
}

func (c *checker) err(n Expr, format string, args ...any) error {
	return errAt(c.src, n.pos(), format, args...)
}

func (c *checker) expr(n Expr) (Type, error) {
	switch x := n.(type) {
	case *Group:
		return c.expr(x.X)
	case *Lit:
		return litType(x.Value), nil
	case *ListLit:
		elem := TAny
		for i, e := range x.Elems {
			if r, isRef := e.(*Ref); isRef && !r.EnumLiteral {
				return Type{}, c.err(e, "%q is not a literal (enum members are allowed only after in)", r.Root)
			}
			t, err := c.expr(e)
			if err != nil {
				return Type{}, err
			}
			if i == 0 {
				elem = t
			} else if !sameKind(elem, t) {
				return Type{}, c.err(e, "list mixes %s and %s", elem, t)
			}
		}
		return ListOf(elem), nil
	case *Ref:
		return c.ref(x)
	case *Unary:
		t, err := c.expr(x.X)
		if err != nil {
			return Type{}, err
		}
		if !isBoolish(t) {
			return Type{}, c.err(x.X, "not needs a bool, got %s", t)
		}
		return TBool, nil
	case *Binary:
		for _, side := range []Expr{x.L, x.R} {
			t, err := c.expr(side)
			if err != nil {
				return Type{}, err
			}
			if !isBoolish(t) {
				return Type{}, c.err(side, "%s needs bool operands, got %s", x.Op, t)
			}
		}
		return TBool, nil
	case *IsNull:
		if _, ok := x.X.(*Ref); !ok {
			return Type{}, c.err(x.X, "is null applies to a parameter reference")
		}
		if _, err := c.expr(x.X); err != nil {
			return Type{}, err
		}
		return TBool, nil
	case *Compare:
		return c.compare(x)
	}
	return Type{}, c.err(n, "unsupported expression")
}

func litType(v any) Type {
	switch q := v.(type) {
	case bool:
		return TBool
	case int64:
		return TInt
	case string:
		return TString
	case nil:
		return Type{Kind: KNull}
	case Quantity:
		return Type{Kind: KQuantity, Name: q.Family}
	}
	return TAny
}

func isBoolish(t Type) bool { return t.Kind == KBool || t.Kind == KAny }

func sameKind(a, b Type) bool {
	if a.Kind == KAny || b.Kind == KAny {
		return true
	}
	if a.Kind != b.Kind {
		return false
	}
	if a.Kind == KQuantity || a.Kind == KNamed {
		return a.Name == b.Name
	}
	return true
}

// ref resolves a reference. An unknown bare identifier is reported by
// compare when it can't be an enum literal.
func (c *checker) ref(r *Ref) (Type, error) {
	if r.EnumLiteral {
		return TString, nil
	}
	t, ok := c.env.Param(r.Root)
	if !ok {
		return Type{}, errAt(c.src, r.Offset, "unknown parameter %q", r.Root)
	}
	for _, st := range r.Steps {
		var args []Type
		if st.IsCall {
			args = []Type{}
			for _, a := range st.Args {
				at, err := c.expr(a)
				if err != nil {
					return Type{}, err
				}
				args = append(args, at)
			}
		}
		nt, err := c.env.Member(t, st.Name, args)
		if err != nil {
			return Type{}, errAt(c.src, st.Offset, "%s: %v", st.Name, err)
		}
		t = nt
	}
	return t, nil
}

// enumOperand resolves a bare identifier as a member of enum when it isn't
// a parameter; it reports whether it did.
func (c *checker) enumOperand(n Expr, enum Type) bool {
	r, ok := n.(*Ref)
	if !ok || len(r.Steps) > 0 || enum.Kind != KEnum {
		return false
	}
	if _, isParam := c.env.Param(r.Root); isParam {
		return false
	}
	if enum.hasMember(r.Root) {
		r.EnumLiteral = true
		return true
	}
	return false
}

func (c *checker) compare(x *Compare) (Type, error) {
	// Enum literals: resolve a bare identifier against the other side's enum.
	operandType := func(n, other Expr) (Type, error) {
		if r, ok := n.(*Ref); ok && len(r.Steps) == 0 {
			if _, isParam := c.env.Param(r.Root); !isParam {
				ot, err := c.expr(other)
				if err != nil {
					return Type{}, err
				}
				if ot.Kind == KList && ot.Elem != nil {
					ot = *ot.Elem
				}
				if c.enumOperand(n, ot) {
					return TString, nil
				}
				if ot.Kind == KEnum {
					return Type{}, c.err(n, "%q is not a member of %s", r.Root, ot)
				}
				return Type{}, c.err(n, "unknown parameter %q", r.Root)
			}
		}
		return c.expr(n)
	}
	if x.Op == "in" {
		if list, ok := x.R.(*ListLit); ok {
			lt, err := c.expr(x.L)
			if err != nil {
				return Type{}, err
			}
			for _, el := range list.Elems {
				if r, isRef := el.(*Ref); isRef && !c.enumOperand(r, lt) {
					if lt.Kind == KEnum {
						return Type{}, c.err(el, "%q is not a member of %s", r.Root, lt)
					}
					return Type{}, c.err(el, "%q is not a literal (list elements are literals or enum members)", r.Root)
				}
				et, err := c.expr(el)
				if err != nil {
					return Type{}, err
				}
				if !comparable(lt, et) {
					return Type{}, c.err(el, "in compares %s with %s", lt, et)
				}
			}
			return TBool, nil
		}
	}
	lt, err := operandType(x.L, x.R)
	if err != nil {
		return Type{}, err
	}
	rt, err := operandType(x.R, x.L)
	if err != nil {
		return Type{}, err
	}
	if lt.Kind == KAny || rt.Kind == KAny {
		return TBool, nil
	}
	switch x.Op {
	case "==", "!=":
		if lt.Kind == KNull || rt.Kind == KNull {
			return Type{}, c.err(x, "compare with null using is null / is not null")
		}
		if !comparable(lt, rt) {
			return Type{}, c.err(x, "%s compares %s with %s", x.Op, lt, rt)
		}
	case "<", "<=", ">", ">=":
		if !(lt.Kind == KInt && rt.Kind == KInt) && !(lt.Kind == KQuantity && rt.Kind == KQuantity && lt.Name == rt.Name) {
			return Type{}, c.err(x, "%s orders %s and %s; it needs int or the same Duration/Bytes family", x.Op, lt, rt)
		}
	case "in":
		if rt.Kind != KList {
			return Type{}, c.err(x.R, "in needs a list on the right, got %s", rt)
		}
		if rt.Elem != nil && !comparable(lt, *rt.Elem) {
			return Type{}, c.err(x, "in compares %s with elements of %s", lt, rt)
		}
	case "contains":
		if lt.Kind != KList {
			return Type{}, c.err(x.L, "contains needs a list on the left, got %s", lt)
		}
		if lt.Elem != nil && !comparable(*lt.Elem, rt) {
			return Type{}, c.err(x, "contains compares elements of %s with %s", lt, rt)
		}
	case "starts_with", "ends_with":
		if !stringy(lt) || !stringy(rt) {
			return Type{}, c.err(x, "%s needs strings, got %s and %s", x.Op, lt, rt)
		}
	case "matches":
		if !stringy(lt) {
			return Type{}, c.err(x.L, "matches needs a string on the left, got %s", lt)
		}
		if !(rt.Kind == KString || rt.Kind == KNamed && rt.Name == "Regex") {
			return Type{}, c.err(x.R, "matches needs a string literal or a Regex parameter, got %s", rt)
		}
	default:
		return Type{}, c.err(x, "unknown operator %s", x.Op)
	}
	return TBool, nil
}

func stringy(t Type) bool { return t.Kind == KString || t.Kind == KEnum || t.Kind == KNamed }

func comparable(a, b Type) bool {
	switch {
	case a.Kind == KEnum && (b.Kind == KString || b.Kind == KEnum):
		return true
	case b.Kind == KEnum && a.Kind == KString:
		return true
	case a.Kind == KNamed && b.Kind == KString, a.Kind == KString && b.Kind == KNamed:
		return true // FilePath == "…" compares the canonical string
	}
	return sameKind(a, b)
}

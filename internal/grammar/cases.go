package grammar

import (
	"errors"
	"fmt"
	"sort"

	"gopkg.in/yaml.v3"
)

// ErrNoCase is returned by Select when no case matches and there is no
// default.
var ErrNoCase = errors.New("no case matched and there is no default")

// Case is one entry of a cases: list.
type Case struct {
	When    *Expression // nil for the default
	Payload *yaml.Node  // the entry's other fields, as a mapping node
	Line    int
}

// Cases is a parsed cases: list (design/v0.3-grammar.md §6).
type Cases struct {
	Entries []Case
}

// ParseCases parses the sequence under a cases: key. Each entry is a
// mapping with exactly one of when: or default:, plus its payload. The
// default, if any, must be last.
func ParseCases(seq *yaml.Node) (*Cases, error) {
	if seq == nil || seq.Kind != yaml.SequenceNode {
		return nil, fmt.Errorf("cases must be a list")
	}
	c := &Cases{}
	for i, entry := range seq.Content {
		if entry.Kind != yaml.MappingNode {
			return nil, fmt.Errorf("line %d: case %d is not a mapping", entry.Line, i)
		}
		payload := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Line: entry.Line, Column: entry.Column}
		var when *Expression
		hasWhen, hasDefault := false, false
		for k := 0; k+1 < len(entry.Content); k += 2 {
			key, val := entry.Content[k], entry.Content[k+1]
			switch key.Value {
			case "when":
				if hasWhen {
					return nil, fmt.Errorf("line %d: case %d has two when: keys", key.Line, i)
				}
				hasWhen = true
				if val.Kind != yaml.ScalarNode {
					return nil, fmt.Errorf("line %d: when must be a string expression", val.Line)
				}
				e, err := ParseExpr(val.Value)
				if err != nil {
					return nil, fmt.Errorf("line %d: when: %w", val.Line, err)
				}
				when = e
			case "default":
				hasDefault = true
				if val.Kind == yaml.MappingNode {
					// "- default: {command: …}" form: the payload is nested.
					payload.Content = append(payload.Content, val.Content...)
				}
			default:
				payload.Content = append(payload.Content, key, val)
			}
		}
		switch {
		case hasWhen && hasDefault:
			return nil, fmt.Errorf("line %d: case %d has both when: and default:", entry.Line, i)
		case !hasWhen && !hasDefault:
			return nil, fmt.Errorf("line %d: case %d has neither when: nor default:", entry.Line, i)
		case hasDefault && i != len(seq.Content)-1:
			return nil, fmt.Errorf("line %d: default must be the last case", entry.Line)
		}
		c.Entries = append(c.Entries, Case{When: when, Payload: payload, Line: entry.Line})
	}
	if len(c.Entries) == 0 {
		return nil, fmt.Errorf("cases is empty")
	}
	return c, nil
}

// HasDefault reports whether the last case is a default.
func (c *Cases) HasDefault() bool { return c.Entries[len(c.Entries)-1].When == nil }

// Check type-checks every when: expression.
func (c *Cases) Check(env Env) error {
	for _, e := range c.Entries {
		if e.When != nil {
			if err := CheckExpr(e.When, env); err != nil {
				return fmt.Errorf("line %d: when: %w", e.Line, err)
			}
		}
	}
	return nil
}

// Select returns the payload of the first case whose when: is true, or
// the default's. An evaluation error is returned (fail closed).
func (c *Cases) Select(vals Values) (*yaml.Node, error) {
	for _, e := range c.Entries {
		if e.When == nil {
			return e.Payload, nil
		}
		ok, err := Eval(e.When, vals)
		if err != nil {
			return nil, fmt.Errorf("line %d: when: %w", e.Line, err)
		}
		if ok {
			return e.Payload, nil
		}
	}
	return nil, ErrNoCase
}

// ForEach is a parameter_mapping iteration block (design/v0.3-grammar.md §5).
type ForEach struct {
	Over  *Ref
	Order string // key | value | declared
	Emit  []*Template
}

// ParseForEach parses a mapping node holding for_each, order and emit.
func ParseForEach(node *yaml.Node) (*ForEach, error) {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("for_each block must be a mapping")
	}
	f := &ForEach{}
	for k := 0; k+1 < len(node.Content); k += 2 {
		key, val := node.Content[k], node.Content[k+1]
		switch key.Value {
		case "for_each":
			r, err := ParseRef(val.Value)
			if err != nil {
				return nil, fmt.Errorf("line %d: for_each: %w", val.Line, err)
			}
			f.Over = r
		case "order":
			switch val.Value {
			case "key", "value", "declared":
				f.Order = val.Value
			default:
				return nil, fmt.Errorf("line %d: order must be key, value or declared", val.Line)
			}
		case "emit":
			if val.Kind != yaml.SequenceNode || len(val.Content) == 0 {
				return nil, fmt.Errorf("line %d: emit must be a non-empty list", val.Line)
			}
			for _, item := range val.Content {
				t, err := ParseTemplate(item.Value)
				if err != nil {
					return nil, fmt.Errorf("line %d: emit: %w", item.Line, err)
				}
				f.Emit = append(f.Emit, t)
			}
		default:
			return nil, fmt.Errorf("line %d: unknown for_each field %q", key.Line, key.Value)
		}
	}
	if f.Over == nil || f.Emit == nil {
		return nil, fmt.Errorf("line %d: for_each needs for_each and emit", node.Line)
	}
	return f, nil
}

// Check checks the iterated reference and each emit template, with key
// and value (maps) or item (lists) bound.
func (f *ForEach) Check(env Env) error {
	c := &checker{src: f.Over.Root, env: env}
	t, err := c.ref(f.Over)
	if err != nil {
		return err
	}
	bound := map[string]Type{}
	switch t.Kind {
	case KMap:
		bound["key"], bound["value"] = TString, *t.Elem
		if f.Order == "" {
			f.Order = "key"
		}
	case KList:
		bound["item"] = *t.Elem
		if f.Order == "" {
			f.Order = "declared"
		}
		if f.Order == "key" {
			return fmt.Errorf("order: key applies to maps")
		}
	case KAny:
	default:
		return fmt.Errorf("for_each iterates a map or list, not %s", t)
	}
	scoped := scopedEnv{Env: env, bound: bound}
	for _, tpl := range f.Emit {
		if err := CheckTemplate(tpl, scoped); err != nil {
			return err
		}
	}
	return nil
}

type scopedEnv struct {
	Env
	bound map[string]Type
}

func (s scopedEnv) Param(name string) (Type, bool) {
	if t, ok := s.bound[name]; ok {
		return t, true
	}
	return s.Env.Param(name)
}

// Expand renders each emit template once per entry, in order. Each
// returned row holds one []Piece per emit template, which the execution
// layer turns into one argv element each.
func (f *ForEach) Expand(vals Values) ([][][]Piece, error) {
	ev := &evaluator{src: f.Over.Root, vals: vals}
	v, found, err := ev.ref(f.Over)
	if err != nil || !found || v == nil {
		return nil, err
	}
	type entry map[string]any
	var entries []entry
	if m, ok := v.(map[string]any); ok {
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		if f.Order == "value" {
			sort.SliceStable(keys, func(i, j int) bool { return String(m[keys[i]]) < String(m[keys[j]]) })
		} else {
			sort.Strings(keys)
		}
		for _, k := range keys {
			entries = append(entries, entry{"key": k, "value": m[k]})
		}
	} else if l, ok := asList(v); ok {
		if f.Order == "value" {
			l = append([]any(nil), l...)
			sort.SliceStable(l, func(i, j int) bool { return String(l[i]) < String(l[j]) })
		}
		for _, it := range l {
			entries = append(entries, entry{"item": it})
		}
	} else {
		return nil, fmt.Errorf("for_each %s: value is %T, not a map or list", f.Over, v)
	}
	var rows [][][]Piece
	for _, e := range entries {
		scoped := scopedValues{Values: vals, bound: e}
		var row [][]Piece
		for _, tpl := range f.Emit {
			pieces, err := Render(tpl, scoped)
			if err != nil {
				return nil, err
			}
			row = append(row, pieces)
		}
		rows = append(rows, row)
	}
	return rows, nil
}

type scopedValues struct {
	Values
	bound map[string]any
}

func (s scopedValues) Resolve(ref *Ref, args [][]any) (any, bool, error) {
	if v, ok := s.bound[ref.Root]; ok && len(ref.Steps) == 0 {
		return v, true, nil
	}
	return s.Values.Resolve(ref, args)
}

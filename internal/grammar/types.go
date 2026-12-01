package grammar

import (
	"fmt"
	"strings"
)

// Kind classifies a Type.
type Kind int

const (
	KAny Kind = iota // unknown; checks involving it pass (used for unresolved registry types)
	KBool
	KInt
	KString
	KQuantity // Name is the family: "Duration" | "Bytes"
	KEnum     // Members lists the values
	KList     // Elem is the element type
	KMap      // Elem is the value type; keys are strings
	KNamed    // a registry type such as FilePath, URL or Regex; Name holds it
	KNull
)

// Type is a static type for checking.
type Type struct {
	Kind    Kind
	Name    string
	Elem    *Type
	Members []string
}

func (t Type) String() string {
	switch t.Kind {
	case KBool:
		return "bool"
	case KInt:
		return "int"
	case KString:
		return "string"
	case KQuantity, KNamed:
		return t.Name
	case KEnum:
		return "enum<" + strings.Join(t.Members, ", ") + ">"
	case KList:
		return "list<" + t.Elem.String() + ">"
	case KMap:
		return "map<string, " + t.Elem.String() + ">"
	case KNull:
		return "null"
	}
	return "any"
}

// Convenience types.
var (
	TBool   = Type{Kind: KBool}
	TInt    = Type{Kind: KInt}
	TString = Type{Kind: KString}
	TAny    = Type{Kind: KAny}
)

// ListOf returns list<elem>.
func ListOf(elem Type) Type { return Type{Kind: KList, Elem: &elem} }

// Env supplies types to the checker.
type Env interface {
	// Param returns a declared parameter's type, or a name bound by an
	// iteration (key, value, item).
	Param(name string) (Type, bool)
	// Member resolves an attribute (args nil) or method call on a value of
	// type on, returning the result type.
	Member(on Type, name string, args []Type) (Type, error)
}

// ParseType parses an LKI type expression as written in a spec signature:
// bool, int, string, enum<a, b>, list<T>, map<string, T>, Duration@1.x,
// Bytes@1.x, or any other registry type (FilePath@1.x).
func ParseType(s string) (Type, error) {
	s = strings.TrimSpace(s)
	if i := strings.Index(s, "@"); i >= 0 && !strings.Contains(s, "<") {
		s = s[:i]
	}
	switch s {
	case "bool":
		return TBool, nil
	case "int":
		return TInt, nil
	case "string":
		return TString, nil
	case "Duration", "Bytes":
		return Type{Kind: KQuantity, Name: s}, nil
	}
	inner := func(prefix string) (string, bool) {
		if strings.HasPrefix(s, prefix+"<") && strings.HasSuffix(s, ">") {
			return s[len(prefix)+1 : len(s)-1], true
		}
		return "", false
	}
	if in, ok := inner("enum"); ok {
		var members []string
		for _, m := range strings.Split(in, ",") {
			if m = strings.TrimSpace(m); m != "" {
				members = append(members, m)
			}
		}
		if len(members) == 0 {
			return Type{}, fmt.Errorf("empty enum")
		}
		return Type{Kind: KEnum, Members: members}, nil
	}
	if in, ok := inner("list"); ok {
		e, err := ParseType(in)
		if err != nil {
			return Type{}, err
		}
		return ListOf(e), nil
	}
	if in, ok := inner("map"); ok {
		k, v, found := strings.Cut(in, ",")
		if !found || strings.TrimSpace(k) != "string" {
			return Type{}, fmt.Errorf("map keys must be string: %q", s)
		}
		e, err := ParseType(v)
		if err != nil {
			return Type{}, err
		}
		return Type{Kind: KMap, Elem: &e}, nil
	}
	if strings.ContainsAny(s, "<>, ") || s == "" {
		return Type{}, fmt.Errorf("unsupported type %q", s)
	}
	return Type{Kind: KNamed, Name: s}, nil
}

func (t Type) hasMember(name string) bool {
	for _, m := range t.Members {
		if m == name {
			return true
		}
	}
	return false
}

package grammar

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// testEnv is a small type environment: parameters plus FilePath and list
// members, standing in for the registry.
type testEnv map[string]Type

func (e testEnv) Param(name string) (Type, bool) { t, ok := e[name]; return t, ok }

func (e testEnv) Member(on Type, name string, args []Type) (Type, error) {
	switch {
	case on.Kind == KNamed && on.Name == "FilePath" && args == nil:
		switch name {
		case "parent":
			return on, nil
		case "basename", "canonical":
			return TString, nil
		case "is_system_path":
			return TBool, nil
		}
	case on.Kind == KList && on.Elem.Name == "FilePath":
		if name == "all_within" && len(args) == 1 && args[0].Name == "FilePath" {
			return TBool, nil
		}
		if name == "any_is_directory" && args == nil {
			return TBool, nil
		}
	}
	return Type{}, fmt.Errorf("no member %s on %s", name, on)
}

func mustType(t *testing.T, s string) Type {
	t.Helper()
	ty, err := ParseType(s)
	if err != nil {
		t.Fatal(err)
	}
	return ty
}

func specEnv(t *testing.T) testEnv {
	return testEnv{
		"atomic":          TBool,
		"fsync":           TBool,
		"recursive":       TBool,
		"mode":            mustType(t, "enum<replace, append, create_new>"),
		"method":          mustType(t, "enum<GET, HEAD, POST>"),
		"output":          mustType(t, "FilePath@1.x"),
		"path":            mustType(t, "FilePath@1.x"),
		"paths":           mustType(t, "list<FilePath@1.x>"),
		"repository_path": mustType(t, "FilePath@1.x"),
		"max_size":        mustType(t, "Bytes@1.x"),
		"timeout":         mustType(t, "Duration@1.x"),
		"count":           TInt,
		"name":            TString,
		"tags":            mustType(t, "list<string>"),
		"headers":         mustType(t, "map<string, string>"),
		"include_glob":    TString,
		"exclude_glob":    TString,
	}
}

// testValues resolves parameters from a map, with FilePath attributes and
// the all_within method computed lexically.
type testValues map[string]any

func (v testValues) Resolve(ref *Ref, args [][]any) (any, bool, error) {
	val, ok := v[ref.Root]
	if !ok {
		return nil, false, nil
	}
	for i, st := range ref.Steps {
		switch st.Name {
		case "parent":
			val = filepath.Dir(val.(string))
		case "basename":
			val = filepath.Base(val.(string))
		case "all_within":
			base := args[i][0].(string)
			for _, p := range val.([]any) {
				if !strings.HasPrefix(p.(string), base+"/") {
					return false, true, nil
				}
			}
			val = true
		default:
			return nil, false, fmt.Errorf("no %s", st.Name)
		}
	}
	return val, true, nil
}

func TestExpressions(t *testing.T) {
	vals := testValues{
		"atomic": true, "fsync": false, "mode": "append", "method": "HEAD",
		"paths": []any{"/repo/a", "/repo/b/c"}, "repository_path": "/repo",
		"max_size": Quantity{"Bytes", 5e6}, "timeout": Quantity{"Duration", 45}, "count": 3,
		"name": "report.txt", "tags": []any{"x", "y"}, "recursive": false,
	}
	for _, c := range []struct {
		src  string
		want bool
	}{
		{"atomic == true and mode == append", true},
		{"atomic == true and fsync == true", false},
		{"atomic", true},
		{"not atomic or fsync", false},
		{"method == HEAD implies output is null", true},
		{"paths is not null implies paths.all_within(repository_path)", true},
		{"(include_glob is not null or exclude_glob is not null) implies recursive == true", true},
		{"max_size <= 10MB", true},
		{"max_size > 1GB", false},
		{"timeout >= 30s and timeout < 1m", true},
		{"count in [1, 2, 3]", true},
		{"tags contains \"y\"", true},
		{"name starts_with \"rep\" and name ends_with \".txt\"", true},
		{"name matches \"^[a-z]+\\\\.txt$\"", true},
		{"mode in [replace, create_new]", false},
		{"not (atomic and not fsync)", false},
		{"output != path", false}, // both absent: null equals null
	} {
		t.Run(c.src, func(t *testing.T) {
			e, err := ParseExpr(c.src)
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			if err := CheckExpr(e, specEnv(t)); err != nil {
				t.Fatalf("check: %v", err)
			}
			got, err := Eval(e, vals)
			if err != nil {
				t.Fatalf("eval: %v", err)
			}
			if got != c.want {
				t.Errorf("= %v, want %v", got, c.want)
			}
		})
	}
}

func TestExpressionErrors(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"atomic ==", "1:10: unexpected end of expression"},
		{"a implies b implies c", "implies does not chain"},
		{"mode = append", "did you mean \"==\""},
		{"name is bytes", "expected null after is"},
		{"(atomic", "expected )"},
		{"\"unterminated", "unterminated string"},
		{"x > 10XB", "unknown unit"},
		{"paths.", "expected an attribute or method name"},
	} {
		_, err := ParseExpr(c.src)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("ParseExpr(%q) = %v, want %q", c.src, err, c.want)
		}
	}
	env := specEnv(t)
	for _, c := range []struct{ src, want string }{
		{"mode == appendd", "not a member of enum"},
		{"bogus == true", "unknown parameter \"bogus\""},
		{"output == null", "using is null"},
		{"name > 3", "orders string and int"},
		{"max_size > 30s", "same Duration/Bytes family"},
		{"name", "is string, not bool"},
		{"atomic and name", "and needs bool operands"},
		{"count contains 1", "contains needs a list"},
		{"path.size > 1", "no member size"},
		{"name matches count", "matches needs a string literal or a Regex parameter"},
	} {
		e, err := ParseExpr(c.src)
		if err != nil {
			if strings.Contains(err.Error(), c.want) {
				continue
			}
			t.Errorf("ParseExpr(%q): %v", c.src, err)
			continue
		}
		err = CheckExpr(e, env)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("CheckExpr(%q) = %v, want %q", c.src, err, c.want)
		}
	}
	// Positions point at the offending token.
	e, _ := ParseExpr("atomic and\n  bogus == true")
	err := CheckExpr(e, env)
	var ge *Error
	if !errors.As(err, &ge) || ge.Pos.Line != 2 || ge.Pos.Col != 3 {
		t.Errorf("position = %v, want 2:3", err)
	}
	// Eval fails closed on an unresolvable value.
	e, _ = ParseExpr("count > 1")
	if _, err := Eval(e, testValues{"count": "three"}); err == nil {
		t.Error("ordering a string should fail, not return false")
	}
}

func TestTemplates(t *testing.T) {
	tp, err := ParseTemplate("git -C {repository_path} add -- {paths[ ]} {{literal}} {name|url_encoded|json_escaped}")
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckTemplate(tp, specEnv(t)); err != nil {
		t.Fatal(err)
	}
	refs := tp.Refs()
	if len(refs) != 3 || refs[1].Root != "paths" {
		t.Fatalf("refs = %v", refs)
	}
	pieces, err := Render(tp, testValues{"repository_path": "/repo", "paths": []any{"a", "b"}, "name": "x y"})
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, p := range pieces {
		if p.IsValue {
			b.WriteString("<" + p.Ref.Root + ">")
		} else {
			b.WriteString(p.Literal)
		}
	}
	if got := b.String(); got != "git -C <repository_path> add -- <paths> {literal} <name>" {
		t.Errorf("rendered skeleton = %q", got)
	}
	if *pieces[3].Separator != " " || pieces[5].Modifiers[1] != "json_escaped" {
		t.Errorf("separator/modifiers lost: %+v", pieces)
	}

	partial, err := ParseTemplate("{repository_path}/.git")
	if err != nil || len(partial.Parts) != 2 || partial.Parts[1].Text != "/.git" {
		t.Errorf("partial interpolation: %+v %v", partial, err)
	}

	for _, c := range []struct{ src, want string }{
		{"find . -exec cat {} \\;", "empty placeholder"},
		{"a } b", "unmatched }"},
		{"{a{b}}", "nested placeholders"},
		{"{name", "unterminated placeholder"},
		{"{name[,}", "unterminated list separator"},
		{"{name|}", "empty modifier"},
	} {
		if _, err := ParseTemplate(c.src); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("ParseTemplate(%q) = %v, want %q", c.src, err, c.want)
		}
	}
	for _, c := range []struct{ src, want string }{
		{"{bogus}", "unknown parameter"},
		{"{name|shell_quotedd}", "unknown modifier"},
		{"{name[,]}", "needs a list"},
		{"{path.nope}", "no member nope"},
	} {
		tp, err := ParseTemplate(c.src)
		if err != nil {
			t.Fatalf("ParseTemplate(%q): %v", c.src, err)
		}
		if err := CheckTemplate(tp, specEnv(t)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("CheckTemplate(%q) = %v, want %q", c.src, err, c.want)
		}
	}
}

func yamlNode(t *testing.T, src string) *yaml.Node {
	t.Helper()
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(src), &doc); err != nil {
		t.Fatal(err)
	}
	return doc.Content[0]
}

func TestCases(t *testing.T) {
	seq := yamlNode(t, `
- when: "atomic == true and mode == replace"
  command: "atomic replace"
- when: "atomic == true"
  command: "atomic other"
- default:
  command: "plain"
`)
	c, err := ParseCases(seq)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Check(specEnv(t)); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		vals testValues
		want string
	}{
		{testValues{"atomic": true, "mode": "replace"}, "atomic replace"},
		{testValues{"atomic": true, "mode": "append"}, "atomic other"},
		{testValues{"atomic": false, "mode": "append"}, "plain"},
	} {
		p, err := c.Select(tc.vals)
		if err != nil {
			t.Fatal(err)
		}
		if got := p.Content[1].Value; got != tc.want {
			t.Errorf("Select(%v) = %q, want %q", tc.vals, got, tc.want)
		}
	}
	noDefault, _ := ParseCases(yamlNode(t, `- when: "atomic"
  value: x`))
	if _, err := noDefault.Select(testValues{"atomic": false}); !errors.Is(err, ErrNoCase) {
		t.Errorf("no match = %v, want ErrNoCase", err)
	}
	for _, c := range []struct{ src, want string }{
		{"- default:\n  value: a\n- when: atomic\n  value: b", "default must be the last case"},
		{"- value: a", "neither when: nor default:"},
		{"- when: atomic\n  default:\n  value: a", "both when: and default:"},
		{"- when: \"atomic ==\"\n  value: a", "unexpected end"},
		{"x: 1", "cases must be a list"},
	} {
		if _, err := ParseCases(yamlNode(t, c.src)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("ParseCases(%q) = %v, want %q", c.src, err, c.want)
		}
	}
}

func TestForEach(t *testing.T) {
	f, err := ParseForEach(yamlNode(t, `
for_each: headers
emit: ["--header", "{key}: {value}"]
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Check(specEnv(t)); err != nil {
		t.Fatal(err)
	}
	rows, err := f.Expand(testValues{"headers": map[string]any{"X-B": "2", "Accept": "json"}})
	if err != nil {
		t.Fatal(err)
	}
	render := func(ps []Piece) string {
		var b strings.Builder
		for _, p := range ps {
			if p.IsValue {
				b.WriteString(String(p.Value))
			} else {
				b.WriteString(p.Literal)
			}
		}
		return b.String()
	}
	var got []string
	for _, row := range rows {
		for _, el := range row {
			got = append(got, render(el))
		}
	}
	if strings.Join(got, "|") != "--header|Accept: json|--header|X-B: 2" {
		t.Errorf("expanded = %q (want keys sorted)", got)
	}

	lst, _ := ParseForEach(yamlNode(t, "for_each: tags\nemit: [\"--tag={item}\"]"))
	if err := lst.Check(specEnv(t)); err != nil {
		t.Fatal(err)
	}
	if rows, _ := lst.Expand(testValues{"tags": []any{"b", "a"}}); render(rows[0][0]) != "--tag=b" {
		t.Errorf("lists keep declared order: %v", rows)
	}
	bad, _ := ParseForEach(yamlNode(t, "for_each: name\nemit: [\"{item}\"]"))
	if err := bad.Check(specEnv(t)); err == nil || !strings.Contains(err.Error(), "iterates a map or list") {
		t.Errorf("for_each over a string: %v", err)
	}
	if _, err := ParseForEach(yamlNode(t, "for_each: tags\nemit: []")); err == nil {
		t.Error("empty emit accepted")
	}
}

func TestParseType(t *testing.T) {
	for in, want := range map[string]string{
		"bool": "bool", "FilePath@1.x": "FilePath", "list<FilePath@1.x>": "list<FilePath>",
		"map<string, string>": "map<string, string>", "enum<a, b>": "enum<a, b>", "Duration@1.x": "Duration",
	} {
		ty, err := ParseType(in)
		if err != nil || ty.String() != want {
			t.Errorf("ParseType(%q) = %v %v, want %s", in, ty, err, want)
		}
	}
	if _, err := ParseType("map<int, string>"); err == nil {
		t.Error("map with non-string keys accepted")
	}
}

func FuzzParseExpr(f *testing.F) {
	for _, s := range []string{"a == b", "not (x and y) implies z is null", "p.m(q, 1, \"s\") in [1, 2]", "x >= 10MB", ""} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, src string) {
		e, err := ParseExpr(src)
		if err != nil {
			return
		}
		_ = CheckExpr(e, testEnv{})
		_ = e.Refs()
	})
}

func FuzzParseTemplate(f *testing.F) {
	for _, s := range []string{"cat -- {path}", "{a[ ]|url_encoded} {{x}}", "{p.m(q)}/x", "}", "{"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, src string) {
		tp, err := ParseTemplate(src)
		if err != nil {
			return
		}
		_ = CheckTemplate(tp, testEnv{})
		_, _ = Render(tp, testValues{})
	})
}

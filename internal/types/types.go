// Package types loads the v0.3 type and tool registries
// (design/v0.3-registries.md, #156): types/v0.<n>/ and
// registries/tools/v0.<n>/. v0.2 specs keep the inlined definitions in
// internal/projection, which their projections depend on byte for byte.
package types

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/playgroundlogic/lki/internal/grammar"
)

// RegistryDirEnv overrides where registries are found.
const RegistryDirEnv = "LKI_REGISTRY_DIR"

// Attribute is a declared structural or observed attribute.
type Attribute struct {
	Type        string `yaml:"type"`
	Since       string `yaml:"since,omitempty"`
	Description string `yaml:"description,omitempty"`
}

// Method is a declared method, possibly on a compound type ("list<FilePath>").
type Method struct {
	On          string   `yaml:"on,omitempty"`
	Params      []string `yaml:"params"`
	Returns     string   `yaml:"returns"`
	Observed    bool     `yaml:"observed,omitempty"`
	Description string   `yaml:"description,omitempty"`
}

// TypeDef is one type or entity file.
type TypeDef struct {
	Registry    string `yaml:"lki_registry"`
	Kind        string `yaml:"kind"` // type | entity
	Name        string `yaml:"name"`
	TypeVersion string `yaml:"type_version"`
	Predecessor string `yaml:"predecessor,omitempty"`
	Description string `yaml:"description,omitempty"`
	Cedar       struct {
		Entity string `yaml:"entity"`
		ID     string `yaml:"id"`
	} `yaml:"cedar,omitempty"`
	Structural map[string]Attribute `yaml:"structural_attributes,omitempty"`
	Observed   map[string]Attribute `yaml:"observed_attributes,omitempty"`
	Methods    map[string]Method    `yaml:"methods,omitempty"`
	ParseRules map[string]any       `yaml:"parse_rules,omitempty"`
	Path       string               `yaml:"-"`
}

// Attribute returns a structural or observed attribute.
func (t *TypeDef) Attribute(name string) (Attribute, bool) {
	if a, ok := t.Structural[name]; ok {
		return a, true
	}
	a, ok := t.Observed[name]
	return a, ok
}

// Variant is one flavor of a tool (GNU, BSD).
type Variant struct {
	Name  string `yaml:"name"`
	Match string `yaml:"match,omitempty"` // substring of the version probe's first line
}

// Feature names a tool capability and the variants that have it.
type Feature struct {
	Variants []string `yaml:"variants"`
}

// Tool is one tool registry entry.
type Tool struct {
	Name             string             `yaml:"name"`
	Executable       string             `yaml:"executable"`
	IsSystemCritical bool               `yaml:"is_system_critical,omitempty"`
	EndOfOptions     string             `yaml:"end_of_options"` // "--" | none
	VersionProbe     []string           `yaml:"version_probe,omitempty"`
	Variants         []Variant          `yaml:"variants,omitempty"`
	Features         map[string]Feature `yaml:"features,omitempty"`
}

type toolFile struct {
	Registry        string `yaml:"lki_registry"`
	Kind            string `yaml:"kind"`
	RegistryVersion string `yaml:"registry_version"`
	Tools           []Tool `yaml:"tools"`
}

// Registry is the loaded type catalog and tool registry for one format.
type Registry struct {
	Format       string
	ToolsVersion string
	types        map[string][]*TypeDef // by name, ascending type_version
	tools        map[string]*Tool
}

// Locate returns the directory holding types/ and registries/: the
// LKI_REGISTRY_DIR override, else two levels above the specs directory
// (specs/cli → the repository root).
func Locate(specsDir string) string {
	if d := os.Getenv(RegistryDirEnv); d != "" {
		return d
	}
	return filepath.Clean(filepath.Join(specsDir, "..", ".."))
}

// Load reads <root>/types/v<format>/ and <root>/registries/tools/v<format>/.
func Load(root, format string) (*Registry, error) {
	r := &Registry{Format: format, types: map[string][]*TypeDef{}, tools: map[string]*Tool{}}
	typesDir := filepath.Join(root, "types", "v"+format)
	err := filepath.WalkDir(typesDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".lki.yaml") {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		var t TypeDef
		dec := yaml.NewDecoder(strings.NewReader(string(data)))
		dec.KnownFields(true)
		if err := dec.Decode(&t); err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		if t.Registry != format || (t.Kind != "type" && t.Kind != "entity") || t.Name == "" || t.TypeVersion == "" {
			return fmt.Errorf("%s: need lki_registry %q, kind type|entity, name and type_version", p, format)
		}
		if want := t.TypeVersion + ".lki.yaml"; filepath.Base(p) != want || filepath.Base(filepath.Dir(p)) != t.Name {
			return fmt.Errorf("%s: file must be %s/%s", p, t.Name, want)
		}
		t.Path = p
		r.types[t.Name] = append(r.types[t.Name], &t)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("type registry: %w", err)
	}
	if len(r.types) == 0 {
		return nil, fmt.Errorf("type registry %s is empty or missing", typesDir)
	}
	for _, defs := range r.types {
		sort.Slice(defs, func(i, j int) bool { return versionLess(defs[i].TypeVersion, defs[j].TypeVersion) })
	}

	toolsPath := filepath.Join(root, "registries", "tools", "v"+format, "tools.lki.yaml")
	data, err := os.ReadFile(toolsPath)
	if err != nil {
		return nil, fmt.Errorf("tool registry: %w", err)
	}
	var tf toolFile
	dec := yaml.NewDecoder(strings.NewReader(string(data)))
	dec.KnownFields(true)
	if err := dec.Decode(&tf); err != nil {
		return nil, fmt.Errorf("%s: %w", toolsPath, err)
	}
	if tf.Registry != format || tf.Kind != "tools" || tf.RegistryVersion == "" {
		return nil, fmt.Errorf("%s: need lki_registry %q, kind tools and registry_version", toolsPath, format)
	}
	r.ToolsVersion = tf.RegistryVersion
	for i := range tf.Tools {
		t := &tf.Tools[i]
		if t.Name == "" || t.Executable == "" {
			return nil, fmt.Errorf("%s: tool %d needs name and executable", toolsPath, i)
		}
		if t.EndOfOptions != "--" && t.EndOfOptions != "none" {
			return nil, fmt.Errorf("%s: tool %s: end_of_options must be \"--\" or none", toolsPath, t.Name)
		}
		if _, dup := r.tools[t.Name]; dup {
			return nil, fmt.Errorf("%s: tool %s declared twice", toolsPath, t.Name)
		}
		for f, feat := range t.Features {
			for _, v := range feat.Variants {
				if !t.hasVariant(v) {
					return nil, fmt.Errorf("%s: tool %s feature %s names unknown variant %s", toolsPath, t.Name, f, v)
				}
			}
		}
		r.tools[t.Name] = t
	}
	return r, nil
}

func (t *Tool) hasVariant(name string) bool {
	for _, v := range t.Variants {
		if v.Name == name {
			return true
		}
	}
	return false
}

// Type resolves a reference such as "FilePath@1.x" (highest 1.y.z),
// "FilePath@1.1.x" or "FilePath@1.1.0", or a bare name (highest version).
func (r *Registry) Type(ref string) (*TypeDef, error) {
	name, pin, _ := strings.Cut(ref, "@")
	defs := r.types[name]
	if len(defs) == 0 {
		return nil, fmt.Errorf("type %s is not in the v%s registry", name, r.Format)
	}
	for i := len(defs) - 1; i >= 0; i-- {
		if pinMatches(pin, defs[i].TypeVersion) {
			return defs[i], nil
		}
	}
	return nil, fmt.Errorf("no %s version matches @%s in the v%s registry", name, pin, r.Format)
}

// Tool returns a tool registry entry.
func (r *Registry) Tool(name string) (*Tool, bool) {
	t, ok := r.tools[name]
	return t, ok
}

// Tools returns every tool, sorted by name.
func (r *Registry) Tools() []*Tool {
	out := make([]*Tool, 0, len(r.tools))
	for _, t := range r.tools {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// TypesVersion is the highest type_version per name, as "Name@v" pairs,
// sorted: a summary for the audit resolution record.
func (r *Registry) TypesVersion() []string {
	var out []string
	for name, defs := range r.types {
		out = append(out, name+"@"+defs[len(defs)-1].TypeVersion)
	}
	sort.Strings(out)
	return out
}

func pinMatches(pin, version string) bool {
	if pin == "" {
		return true
	}
	p, v := strings.Split(pin, "."), strings.Split(version, ".")
	for i, part := range p {
		if part == "x" {
			return true
		}
		if i >= len(v) || part != v[i] {
			return false
		}
	}
	return len(p) == len(v)
}

func versionLess(a, b string) bool {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(pa) && i < len(pb); i++ {
		x, _ := strconv.Atoi(pa[i])
		y, _ := strconv.Atoi(pb[i])
		if x != y {
			return x < y
		}
	}
	return len(pa) < len(pb)
}

// Env adapts a parameter signature and the registry to grammar.Env:
// attributes and methods resolve through the type files.
type Env struct {
	Registry *Registry
	Params   map[string]grammar.Type
}

// Param implements grammar.Env.
func (e Env) Param(name string) (grammar.Type, bool) {
	t, ok := e.Params[name]
	return t, ok
}

// Member implements grammar.Env.
func (e Env) Member(on grammar.Type, name string, args []grammar.Type) (grammar.Type, error) {
	typeName, compound := "", ""
	switch on.Kind {
	case grammar.KNamed, grammar.KQuantity:
		typeName = on.Name
	case grammar.KList:
		if on.Elem != nil {
			typeName, compound = on.Elem.Name, "list<"+on.Elem.Name+">"
		}
		if name == "length" && args == nil {
			return grammar.TInt, nil
		}
	case grammar.KMap, grammar.KString:
		if name == "length" && args == nil {
			return grammar.TInt, nil
		}
	}
	if typeName == "" {
		return grammar.Type{}, fmt.Errorf("%s has no attribute or method %s", on, name)
	}
	def, err := e.Registry.Type(typeName)
	if err != nil {
		return grammar.Type{}, err
	}
	if args == nil && compound == "" {
		if a, ok := def.Attribute(name); ok {
			return grammar.ParseType(a.Type)
		}
	}
	if m, ok := def.Methods[name]; ok {
		if (m.On == "" && compound != "") || (m.On != "" && m.On != compound) {
			return grammar.Type{}, fmt.Errorf("%s is a method on %s, not %s", name, orDefault(m.On, typeName), on)
		}
		if args == nil {
			args = []grammar.Type{}
		}
		if len(args) != len(m.Params) {
			return grammar.Type{}, fmt.Errorf("%s takes %d argument(s), got %d", name, len(m.Params), len(args))
		}
		for i, p := range m.Params {
			pt, err := grammar.ParseType(p)
			if err != nil {
				return grammar.Type{}, err
			}
			if args[i].Kind != grammar.KAny && (args[i].Kind != pt.Kind || args[i].Name != pt.Name) {
				return grammar.Type{}, fmt.Errorf("%s argument %d is %s, want %s", name, i+1, args[i], pt)
			}
		}
		return grammar.ParseType(m.Returns)
	}
	return grammar.Type{}, fmt.Errorf("%s has no attribute or method %s", on, name)
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

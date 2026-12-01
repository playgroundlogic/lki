package validate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/playgroundlogic/lki/internal/spec"
	"github.com/playgroundlogic/lki/internal/types"
)

// #156: v0.3 specs resolve type and tool references against the v0.3
// registries; v0.2 specs keep the placeholder checks.
func TestRegistryResolutionV03(t *testing.T) {
	saved := spec.SupportedFormatVersions
	spec.SupportedFormatVersions = append(append([]string(nil), saved...), "0.3")
	t.Cleanup(func() { spec.SupportedFormatVersions = saved })

	reg, err := types.Load(filepath.Join("..", ".."), "0.3")
	if err != nil {
		t.Fatal(err)
	}
	v2, err := os.ReadFile(filepath.Join("..", "..", "specs", "cli", "grep_files", "v2.0.0.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	src := strings.Replace(string(v2), `lki_version: "0.2"`, `lki_version: "0.3"`, 1)
	load := func(body string) *spec.Spec {
		p := filepath.Join(t.TempDir(), "s.yaml")
		os.WriteFile(p, []byte(body), 0o644)
		s, err := spec.LoadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	cfg := Config{Registries: map[string]*types.Registry{"0.3": reg}}
	registryErrors := func(s *spec.Spec) []string {
		var out []string
		for _, iss := range Validate(s, cfg) {
			if iss.Severity == Error && (iss.Section == "Chapter 5" || iss.Section == "Chapter 9.6") {
				out = append(out, iss.Message)
			}
		}
		return out
	}

	// grep_files v2.0.0 names its rg implementation "ripgrep" (#147): the
	// v0.3 tool registry knows it only as rg.
	errs := registryErrors(load(src))
	if len(errs) != 1 || !strings.Contains(errs[0], `tool "ripgrep" is not in the v0.3 tool registry`) {
		t.Errorf("errors = %q", errs)
	}
	if errs := registryErrors(load(strings.Replace(src, "tool: ripgrep", "tool: rg", 1))); len(errs) != 0 {
		t.Errorf("fixed spec still errors: %q", errs)
	}
	if errs := registryErrors(load(strings.Replace(strings.Replace(src, "tool: ripgrep", "tool: rg", 1), "FilePath@1.x", "FilePath@9.x", -1))); len(errs) != 1 || !strings.Contains(errs[0], "no FilePath version matches @9.x") {
		t.Errorf("bad pin: %q", errs)
	}
}

func TestNamedTypes(t *testing.T) {
	for in, want := range map[string]string{
		"list<FilePath@1.x>":   "FilePath@1.x",
		"map<string, URL@1.x>": "URL@1.x",
		"enum<utf_8, latin_1>": "",
		"union<string, bytes>": "",
		"Duration@1.x":         "Duration@1.x",
		"DirectoryListing@1.x": "DirectoryListing@1.x",
	} {
		if got := strings.Join(namedTypes(in), ","); got != want {
			t.Errorf("namedTypes(%q) = %q, want %q", in, got, want)
		}
	}
}

// #152: v0.3 specs' capability expressions and templates must compile
// under the strict grammar; the errors are reported per field.
func TestGrammarV03(t *testing.T) {
	saved := spec.SupportedFormatVersions
	spec.SupportedFormatVersions = append(append([]string(nil), saved...), "0.3")
	t.Cleanup(func() { spec.SupportedFormatVersions = saved })
	reg, err := types.Load(filepath.Join("..", ".."), "0.3")
	if err != nil {
		t.Fatal(err)
	}
	v2, _ := os.ReadFile(filepath.Join("..", "..", "specs", "cli", "write_file", "v2.0.0.yaml"))
	src := strings.Replace(string(v2), `lki_version: "0.2"`, `lki_version: "0.3"`, 1)
	cfg := Config{Registries: map[string]*types.Registry{"0.3": reg}}
	grammarErrors := func(body string) []string {
		p := filepath.Join(t.TempDir(), "s.yaml")
		os.WriteFile(p, []byte(body), 0o644)
		s, err := spec.LoadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, iss := range Validate(s, cfg) {
			if iss.Severity == Error && iss.Section == "Chapter 6" {
				out = append(out, iss.Message)
			}
		}
		return out
	}
	if errs := grammarErrors(src); len(errs) != 0 {
		t.Errorf("write_file capabilities should compile: %q", errs)
	}
	bad := strings.Replace(src, `required_if: "atomic == false"`, `required_if: "atomic = false"`, 1)
	if errs := grammarErrors(bad); len(errs) != 1 || !strings.Contains(errs[0], `did you mean "=="`) {
		t.Errorf("bad required_if: %q", errs)
	}
}

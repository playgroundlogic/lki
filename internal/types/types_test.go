package types

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/playgroundlogic/lki/internal/grammar"
)

func repoRegistry(t *testing.T) *Registry {
	t.Helper()
	r, err := Load(filepath.Join("..", ".."), "0.3")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestLoadShippedRegistry(t *testing.T) {
	r := repoRegistry(t)
	fp, err := r.Type("FilePath@1.x")
	if err != nil || fp.TypeVersion != "1.1.0" || fp.Cedar.Entity != "Lki::FilePath" {
		t.Fatalf("FilePath@1.x = %+v %v", fp, err)
	}
	for _, a := range []string{"canonical", "parent", "is_vcs_metadata", "is_user_home_other", "is_shared_tmp"} {
		if _, ok := fp.Attribute(a); !ok {
			t.Errorf("FilePath lacks %s", a)
		}
	}
	if _, err := r.Type("FilePath@2.x"); err == nil {
		t.Error("FilePath@2.x resolved")
	}
	if _, err := r.Type("Nope@1.x"); err == nil {
		t.Error("unknown type resolved")
	}
	find, ok := r.Tool("find")
	if !ok || find.EndOfOptions != "none" || len(find.Features["printf"].Variants) != 1 {
		t.Errorf("find = %+v", find)
	}
	// Every tool the v2.0.0 specs name (rg, not "ripgrep": #147) is registered.
	for _, name := range []string{"cat", "chmod", "curl", "find", "git", "grep", "ls", "mkdir", "mktemp", "mv", "rg", "rm", "sh", "sync", "wget"} {
		if _, ok := r.Tool(name); !ok {
			t.Errorf("tool %s missing", name)
		}
	}
	if r.ToolsVersion != "0.3.0" || len(r.TypesVersion()) < 7 {
		t.Errorf("versions: tools %s, types %v", r.ToolsVersion, r.TypesVersion())
	}
}

func TestEnvResolvesThroughRegistry(t *testing.T) {
	r := repoRegistry(t)
	ty := func(s string) grammar.Type {
		v, err := grammar.ParseType(s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	env := Env{Registry: r, Params: map[string]grammar.Type{
		"path": ty("FilePath@1.x"), "paths": ty("list<FilePath@1.x>"), "repository_path": ty("FilePath@1.x"),
		"url": ty("URL@1.x"), "timeout": ty("Duration@1.x"),
	}}
	for _, src := range []string{
		"paths is not null implies paths.all_within(repository_path)",
		"path.parent.is_system_path == false",
		"not url.is_private_address and url.port == 443",
		"paths.any_is_directory implies paths.length > 0",
		"timeout.seconds <= 300",
	} {
		e, err := grammar.ParseExpr(src)
		if err != nil {
			t.Fatal(err)
		}
		if err := grammar.CheckExpr(e, env); err != nil {
			t.Errorf("%s: %v", src, err)
		}
	}
	for src, want := range map[string]string{
		"path.all_within(repository_path)": "method on list<FilePath>",
		"paths.all_within(url)":            "argument 1 is URL",
		"paths.all_within()":               "takes 1 argument",
		"path.owner == \"x\"":              "no attribute or method owner",
		"url.is_private_address(path)":     "no attribute or method is_private_address",
	} {
		e, err := grammar.ParseExpr(src)
		if err != nil {
			t.Fatal(err)
		}
		if err := grammar.CheckExpr(e, env); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", src, err, want)
		}
	}
}

func TestLoadRejectsMalformed(t *testing.T) {
	root := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(root, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(body), 0o644)
	}
	tools := "lki_registry: \"0.3\"\nkind: tools\nregistry_version: \"0.3.0\"\ntools:\n  - {name: cat, executable: cat, end_of_options: \"--\"}\n"
	write("registries/tools/v0.3/tools.lki.yaml", tools)
	write("types/v0.3/FilePath/1.0.0.lki.yaml", "lki_registry: \"0.3\"\nkind: type\nname: FilePath\ntype_version: \"1.0.0\"\nunknown_field: 1\n")
	if _, err := Load(root, "0.3"); err == nil || !strings.Contains(err.Error(), "unknown_field") {
		t.Errorf("unknown field: %v", err)
	}
	write("types/v0.3/FilePath/1.0.0.lki.yaml", "lki_registry: \"0.3\"\nkind: type\nname: FilePath\ntype_version: \"1.2.0\"\n")
	if _, err := Load(root, "0.3"); err == nil || !strings.Contains(err.Error(), "file must be FilePath/1.2.0.lki.yaml") {
		t.Errorf("misnamed file: %v", err)
	}
	write("types/v0.3/FilePath/1.0.0.lki.yaml", "lki_registry: \"0.3\"\nkind: type\nname: FilePath\ntype_version: \"1.0.0\"\n")
	write("registries/tools/v0.3/tools.lki.yaml", tools+"  - {name: cat, executable: cat, end_of_options: \"--\"}\n")
	if _, err := Load(root, "0.3"); err == nil || !strings.Contains(err.Error(), "declared twice") {
		t.Errorf("duplicate tool: %v", err)
	}
	write("registries/tools/v0.3/tools.lki.yaml", tools+"  - {name: x, executable: x, end_of_options: maybe}\n")
	if _, err := Load(root, "0.3"); err == nil || !strings.Contains(err.Error(), "end_of_options") {
		t.Errorf("bad end_of_options: %v", err)
	}
	if _, err := Load(t.TempDir(), "0.3"); err == nil {
		t.Error("missing registry loaded")
	}
}

func TestLocate(t *testing.T) {
	t.Setenv(RegistryDirEnv, "")
	if got := Locate(filepath.Join("a", "specs", "cli")); got != "a" {
		t.Errorf("Locate = %s", got)
	}
	t.Setenv(RegistryDirEnv, "/override")
	if got := Locate("anything"); got != "/override" {
		t.Errorf("override = %s", got)
	}
}

func TestPinMatches(t *testing.T) {
	for _, c := range []struct {
		pin, v string
		want   bool
	}{{"1.x", "1.1.0", true}, {"1.1.x", "1.1.3", true}, {"1.1.0", "1.1.0", true}, {"1.1.0", "1.1.1", false}, {"2.x", "1.1.0", false}, {"", "9.0.0", true}} {
		if got := pinMatches(c.pin, c.v); got != c.want {
			t.Errorf("pinMatches(%s, %s) = %v", c.pin, c.v, got)
		}
	}
}

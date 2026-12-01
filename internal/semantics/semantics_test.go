package semantics

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/playgroundlogic/lki/internal/spec"
	"github.com/playgroundlogic/lki/internal/types"
)

func registry(t *testing.T) *types.Registry {
	t.Helper()
	r, err := types.Load(filepath.Join("..", ".."), "0.3")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// asV03 loads a shipped v2.0.0 spec relabelled as format 0.3.
func asV03(t *testing.T, intent string) *spec.Spec {
	t.Helper()
	saved := spec.SupportedFormatVersions
	spec.SupportedFormatVersions = append(append([]string(nil), saved...), "0.3")
	t.Cleanup(func() { spec.SupportedFormatVersions = saved })
	b, err := os.ReadFile(filepath.Join("..", "..", "specs", "cli", intent, "v2.0.0.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), intent+".yaml")
	os.WriteFile(p, []byte(strings.Replace(string(b), `lki_version: "0.2"`, `lki_version: "0.3"`, 1)), 0o644)
	s, err := spec.LoadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// Every capability field and required_if in the shipped specs compiles
// under the strict v0.3 grammar, so their v3.0.0 migration needs no
// capability rewrites beyond the format's new features.
func TestShippedCapabilitiesCompile(t *testing.T) {
	reg := registry(t)
	for _, intent := range []string{"commit_changes", "fetch_url", "grep_files", "list_directory", "read_file", "remove_files", "write_file"} {
		if _, err := Compile(asV03(t, intent), reg); err != nil {
			t.Errorf("%s: %v", intent, err)
		}
	}
}

func TestEvaluation(t *testing.T) {
	c, err := Compile(asV03(t, "write_file"), registry(t))
	if err != nil {
		t.Fatal(err)
	}
	params := map[string]any{"path": "/ws/a/b.txt", "content": "x", "atomic": true, "fsync": false, "create_parents": false, "mode": "replace", "permissions": "0644"}
	if !c.Required("atomic == true and fsync == false", params) {
		t.Error("atomic and not fsync should be required")
	}
	if c.Required("atomic == false", params) {
		t.Error("atomic == false should not be required")
	}
	// Fail closed: a value that can't be evaluated makes the capability required.
	if !c.Required("atomic == true and fsync == false", map[string]any{"atomic": "yes", "fsync": false}) {
		t.Error("an unevaluable required_if must count as required")
	}
	if !c.Required("not compiled", params) {
		t.Error("an expression that wasn't compiled must count as required")
	}
	got, err := c.Paths("{path.parent}", params)
	if err != nil || len(got) != 1 || got[0] != "/ws/a" {
		t.Errorf("Paths({path.parent}) = %v %v", got, err)
	}
	if _, err := c.Paths("{path.parent}", map[string]any{}); err == nil {
		t.Error("a missing path value should be an error, not an empty path")
	}

	cc, err := Compile(asV03(t, "commit_changes"), registry(t))
	if err != nil {
		t.Fatal(err)
	}
	cp := map[string]any{"repository_path": "/repo", "paths": []any{"/repo/a", "/repo/b"}, "message": "m"}
	got, err = cc.Paths([]any{"{repository_path}/.git", "{repository_path}"}, cp)
	if err != nil || strings.Join(got, ",") != "/repo/.git,/repo" {
		t.Errorf("partial interpolation = %v %v", got, err)
	}
	rm, err := Compile(asV03(t, "remove_files"), registry(t))
	if err != nil {
		t.Fatal(err)
	}
	got, err = rm.Paths(rm.S.Spec.Capability.Filesystem[0].Paths, map[string]any{"paths": []any{"/ws/a", "/ws/b"}})
	if err != nil || strings.Join(got, ",") != "/ws/a,/ws/b" {
		t.Errorf("list expansion = %v %v", got, err)
	}
}

func TestCompileRejectsWhatV02Accepted(t *testing.T) {
	s := asV03(t, "read_file")
	s.Spec.Capability.Filesystem[0].RequiredIf = "encoding == utf8" // not a member of the enum
	if _, err := Compile(s, registry(t)); err == nil || !strings.Contains(err.Error(), "not a member") {
		t.Errorf("unknown enum member: %v", err)
	}
	s = asV03(t, "read_file")
	s.Spec.Capability.Filesystem[0].Paths = "{path.parnet}"
	if _, err := Compile(s, registry(t)); err == nil || !strings.Contains(err.Error(), "parnet") {
		t.Errorf("misspelled attribute: %v", err)
	}
	s = asV03(t, "read_file")
	s.Spec.Capability.Filesystem[0].Paths = "{pth}"
	if _, err := Compile(s, registry(t)); err == nil || !strings.Contains(err.Error(), "unknown parameter") {
		t.Errorf("misspelled parameter: %v", err)
	}
}

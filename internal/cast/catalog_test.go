package cast_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/playgroundlogic/lki/internal/cast"
	"github.com/playgroundlogic/lki/internal/flightplan"
	"github.com/playgroundlogic/lki/internal/spec"
)

// specsWithFakeV3 copies specs/cli and adds read_file v3.0.0 at a second,
// temporarily supported format version, as v0.3 specs will sit beside
// v2.0.0 on disk.
func specsWithFakeV3(t *testing.T) string {
	t.Helper()
	saved := spec.SupportedFormatVersions
	spec.SupportedFormatVersions = append(append([]string(nil), saved...), "0.3")
	t.Cleanup(func() { spec.SupportedFormatVersions = saved })
	// The copy lives outside the repository; point v0.3 sessions at the
	// repository's registries.
	t.Setenv("LKI_REGISTRY_DIR", repoRoot(t))

	dst := t.TempDir()
	src := filepath.Join(repoRoot(t), "specs", "cli")
	err := filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		os.MkdirAll(filepath.Join(dst, filepath.Dir(rel)), 0o755)
		return os.WriteFile(filepath.Join(dst, rel), b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	v2, _ := os.ReadFile(filepath.Join(src, "read_file", "v2.0.0.yaml"))
	v3 := strings.Replace(strings.Replace(string(v2), `lki_version: "0.2"`, `lki_version: "0.3"`, 1), `intent_version: "2.0.0"`, `intent_version: "3.0.0"`, 1)
	if v3 == string(v2) {
		t.Fatal("could not derive a fake v3.0.0 spec")
	}
	os.WriteFile(filepath.Join(dst, "read_file", "v3.0.0.yaml"), []byte(v3), 0o644)
	return dst
}

func TestSessionPinsSpecVersions(t *testing.T) {
	dir := specsWithFakeV3(t)
	fp, err := flightplan.LoadFile(filepath.Join(repoRoot(t), "cmd", "flightplan-compile", "testdata", "example1_json_to_yaml.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := flightplan.Compile(fp, flightplan.CompileConfig{SpecsDir: dir, CompilerVersion: "test"})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range plan.AllowedIntents {
		if r.Intent == "read_file" && r.IntentVersion != "2.0.0" {
			t.Fatalf("a 0.2 flight plan compiled read_file@%s", r.IntentVersion)
		}
	}
	c, err := cast.NewCast(plan, cast.Config{SpecsDir: dir, QuillDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if c.FormatVersion() != "0.2" || c.Specs()["read_file"].Spec.IntentVersion != "2.0.0" {
		t.Errorf("session format %s, read_file@%s; want 0.2 and 2.0.0", c.FormatVersion(), c.Specs()["read_file"].Spec.IntentVersion)
	}
	c.FinalizeQuill(cast.RecallAgentComplete)

	// The resolver executes the same pinned versions.
	specs, format, err := cast.PlanSpecs(plan, dir)
	if err != nil || format != "0.2" || specs["read_file"].Spec.IntentVersion != "2.0.0" {
		t.Errorf("PlanSpecs: %s %v", format, err)
	}

	// A plan pinning a missing version fails, and so do pins spanning formats.
	bad := *plan
	bad.AllowedIntents = append([]flightplan.IntentRecord{{Intent: "read_file", IntentVersion: "9.9.9"}}, plan.AllowedIntents[1:]...)
	if _, err := cast.NewCast(&bad, cast.Config{SpecsDir: dir, QuillDir: t.TempDir()}); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("missing pin: %v", err)
	}
	mixed := *plan
	mixed.AllowedIntents = append([]flightplan.IntentRecord{{Intent: "read_file", IntentVersion: "3.0.0"}}, plan.AllowedIntents...)
	if _, err := cast.NewCast(&mixed, cast.Config{SpecsDir: dir, QuillDir: t.TempDir()}); err == nil || !strings.Contains(err.Error(), "span format versions") {
		t.Errorf("mixed pins: %v", err)
	}
}

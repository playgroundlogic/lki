package spec

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeSpec(t *testing.T, dir, intent, intentVersion, format string) {
	t.Helper()
	p := filepath.Join(dir, intent, "v"+intentVersion+".yaml")
	os.MkdirAll(filepath.Dir(p), 0o755)
	body := "lki_version: \"" + format + "\"\nspec:\n  intent: " + intent + "\n  intent_version: \"" + intentVersion + "\"\n  description: d\n  behavior: b\n  implementation:\n    - tool: cat\n      template: \"cat x\"\n"
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// withFormats temporarily treats extra format versions as supported, so a
// fake second format can be tested before any v0.3 spec exists.
func withFormats(t *testing.T, extra ...string) {
	t.Helper()
	saved := SupportedFormatVersions
	SupportedFormatVersions = append(append([]string(nil), saved...), extra...)
	t.Cleanup(func() { SupportedFormatVersions = saved })
}

func TestCatalog_SelectsByFormatAndPin(t *testing.T) {
	withFormats(t, "0.3")
	dir := t.TempDir()
	writeSpec(t, dir, "read_file", "2.0.0", "0.2")
	writeSpec(t, dir, "read_file", "3.0.0", "0.3")
	writeSpec(t, dir, "fetch_url", "2.0.0", "0.2")
	writeSpec(t, dir, "fetch_url", "10.0.0", "0.3")
	writeSpec(t, dir, "old", "1.0.0", "0.1") // skipped: unsupported

	c, err := LoadCatalog(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(c.Formats(), ","); got != "0.2,0.3" {
		t.Errorf("Formats = %s", got)
	}
	if len(c.Skipped()) != 1 {
		t.Errorf("Skipped = %+v", c.Skipped())
	}
	l2, l3 := c.Latest("0.2"), c.Latest("0.3")
	if l2["read_file"].Spec.IntentVersion != "2.0.0" || l3["read_file"].Spec.IntentVersion != "3.0.0" || l3["fetch_url"].Spec.IntentVersion != "10.0.0" {
		t.Errorf("Latest picked the wrong versions: %v / %v", l2["read_file"].Spec.IntentVersion, l3["fetch_url"].Spec.IntentVersion)
	}

	got, format, err := c.Pinned([]Pin{{"read_file", "2.0.0"}, {"fetch_url", "2.0.0"}}, "0.2")
	if err != nil || format != "0.2" || got["read_file"].Spec.IntentVersion != "2.0.0" {
		t.Errorf("Pinned 0.2: %v %s %v", got, format, err)
	}
	if _, _, err := c.Pinned([]Pin{{"read_file", "2.0.0"}, {"fetch_url", "10.0.0"}}, "0.2"); err == nil || !strings.Contains(err.Error(), "span format versions") {
		t.Errorf("mixed formats: %v", err)
	}
	if _, _, err := c.Pinned([]Pin{{"read_file", "9.9.9"}}, "0.2"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("missing pin: %v", err)
	}
	got, format, err = c.Pinned([]Pin{{"read_file", ""}}, "0.2")
	if err != nil || format != "0.2" || got["read_file"].Spec.IntentVersion != "2.0.0" {
		t.Errorf("unversioned pin falls back to latest 0.2: %v %s %v", got, format, err)
	}
}

func TestCatalog_DuplicateIntentVersion(t *testing.T) {
	dir := t.TempDir()
	writeSpec(t, dir, "read_file", "2.0.0", "0.2")
	writeSpec(t, filepath.Join(dir, "copy"), "read_file", "2.0.0", "0.2")
	if _, err := LoadCatalog(dir); err == nil || !strings.Contains(err.Error(), "duplicate spec read_file@2.0.0") {
		t.Errorf("duplicate: %v", err)
	}
}

func TestCompareIntentVersions(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{{"2.0.0", "3.0.0", -1}, {"10.0.0", "9.0.0", 1}, {"2.0.0", "2.0.0", 0}, {"2.0", "2.0.1", -1}} {
		if got := compareIntentVersions(c.a, c.b); got != c.want {
			t.Errorf("compare(%s,%s)=%d want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestCatalog_ShippedSpecs(t *testing.T) {
	c, err := LoadCatalog(filepath.Join("..", "..", "specs", "cli"))
	if err != nil {
		t.Fatal(err)
	}
	if got := len(c.LatestList("0.2")); got != 7 {
		t.Errorf("latest 0.2 specs = %d, want 7", got)
	}
}

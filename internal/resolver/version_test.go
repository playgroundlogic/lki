package resolver

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/playgroundlogic/lki/internal/spec"
)

// Tests for #14 (F-054): Chapter 8.4 version constraints.

func TestParseConstraintAndMatch(t *testing.T) {
	v := func(s string) Version {
		ver, _, err := parseVersion(s)
		if err != nil {
			t.Fatal(err)
		}
		return ver
	}
	for _, c := range []struct {
		text string
		yes  []string
		no   []string
	}{
		{"curl 8.7.1", []string{"8.7.1"}, []string{"8.7.2", "8.7.0"}},
		{"curl 8.4", []string{"8.4.0", "8.4.9"}, []string{"8.5.0", "8.3.9"}},
		{"curl 7.x", []string{"7.0.0", "7.88.1"}, []string{"8.0.0", "6.9.9"}},
		{"curl 8.4.x", []string{"8.4.0", "8.4.7"}, []string{"8.5.0"}},
		{"curl >= 7.50", []string{"7.50.0", "8.0.0"}, []string{"7.49.9"}},
		{"curl <= 8.0.0", []string{"8.0.0", "7.9.9"}, []string{"8.0.1"}},
		{"curl > 8.0.0", []string{"8.0.1"}, []string{"8.0.0"}},
		{"curl < 8.0.0", []string{"7.99.99"}, []string{"8.0.0"}},
		{"curl 8.0 - 8.4", []string{"8.0.0", "8.4.9"}, []string{"7.99.0", "8.5.0"}},
		{"git 2.30 - 2.42", []string{"2.30.0", "2.42.3"}, []string{"2.43.0", "2.29.9"}},
		{"curl ~> 8.4.1", []string{"8.4.1", "8.4.9"}, []string{"8.4.0", "8.5.0"}},
		{"curl ~> 8.4", []string{"8.4.0", "8.9.0"}, []string{"9.0.0", "8.3.0"}},
		{"curl ^8.4.1", []string{"8.4.1", "8.99.0"}, []string{"9.0.0", "8.4.0"}},
	} {
		con, err := ParseConstraint("curl", c.text)
		if strings.HasPrefix(c.text, "git ") {
			con, err = ParseConstraint("git", c.text)
		}
		if err != nil {
			t.Errorf("ParseConstraint(%q): %v", c.text, err)
			continue
		}
		for _, s := range c.yes {
			if !con.Matches(v(s)) {
				t.Errorf("%q should match %s", c.text, s)
			}
		}
		for _, s := range c.no {
			if con.Matches(v(s)) {
				t.Errorf("%q should not match %s", c.text, s)
			}
		}
	}
}

func TestParseConstraint_Rejects(t *testing.T) {
	for _, c := range []struct{ tool, text string }{
		{"wget", "curl >= 7.50"},                         // mismatched tool name (§8.4.1)
		{"grep", "GNU grep 3.x"},                         // shipped v2.0.0 forms that aren't §8.4.1
		{"find", "find (POSIX) or GNU findutils >= 4.8"}, //
		{"cat", "cat (POSIX)"},                           //
		{"curl", "curl >= seven"},
		{"curl", "curl 1.2.3.4"},
		{"curl", "curlx 1.0"},
	} {
		if _, err := ParseConstraint(c.tool, c.text); err == nil {
			t.Errorf("ParseConstraint(%q, %q) succeeded, want an error", c.tool, c.text)
		}
	}
}

func TestExtractVersion(t *testing.T) {
	for line, want := range map[string]string{
		"git version 2.50.1 (Apple Git-155)":                         "2.50.1",
		"curl 8.7.1 (x86_64-apple-darwin25.0) libcurl/8.7.1":         "8.7.1",
		"ripgrep 14.1.1 (rev 4649aa9700)":                            "14.1.1",
		"GNU Wget 1.21.4 built on darwin23.0.0.":                     "1.21.4",
		"GNU bash, version 5.2.21(1)-release (aarch64-apple-darwin)": "5.2.21",
		"find (GNU findutils) 4.9.0":                                 "4.9.0",
		"tool 3.1":                                                   "3.1.0",
	} {
		got, ok := extractVersion(line)
		if !ok || got.String() != want {
			t.Errorf("extractVersion(%q) = %v, %v; want %s", line, got, ok, want)
		}
	}
	for _, line := range []string{"", "usage: cat [-belnstuv] [file ...]", "darwin25.0"} {
		if v, ok := extractVersion(line); ok {
			t.Errorf("extractVersion(%q) = %v, want none", line, v)
		}
	}
}

func TestCheckVersion(t *testing.T) {
	reject, warns := checkVersion("git", "git >= 2.30", []string{"git 2.30 - 2.42"}, "git version 2.29.2")
	if !strings.Contains(reject, `requires "git >= 2.30", found 2.29.2`) || warns != nil {
		t.Errorf("old git: reject=%q warns=%v", reject, warns)
	}

	reject, warns = checkVersion("git", "git >= 2.30", []string{"git 2.30 - 2.42"}, "git version 2.40.0")
	if reject != "" || len(warns) != 0 {
		t.Errorf("tested git: reject=%q warns=%v", reject, warns)
	}

	reject, warns = checkVersion("git", "git >= 2.30", []string{"git 2.30 - 2.42"}, "git version 2.50.1")
	if reject != "" || len(warns) != 1 || !strings.Contains(warns[0], "untested for git 2.50.1") {
		t.Errorf("newer git: reject=%q warns=%v", reject, warns)
	}

	// A requires outside §8.4.1, or a tool with no --version, warns but
	// doesn't rule the implementation out.
	reject, warns = checkVersion("cat", "cat (POSIX)", []string{"coreutils 9.x", "BSD cat"}, "")
	if reject != "" || len(warns) != 2 {
		t.Errorf("BSD cat: reject=%q warns=%v", reject, warns)
	}
	reject, warns = checkVersion("curl", "curl >= 7.50", nil, "")
	if reject != "" || len(warns) != 1 || !strings.Contains(warns[0], "reports no version") {
		t.Errorf("silent curl: reject=%q warns=%v", reject, warns)
	}
}

// fakeVersionTool writes an executable that prints versionLine for --version.
func fakeVersionTool(t *testing.T, dir, name, versionLine string) {
	t.Helper()
	script := "#!/bin/sh\necho '" + versionLine + "'\n"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestSelectImplementation_RequiresRulesOutOldTool(t *testing.T) {
	dir := t.TempDir()
	fakeVersionTool(t, dir, "lkifake-new", "lkifake-new 2.9.0")
	fakeVersionTool(t, dir, "lkifake-old", "lkifake-old 1.5.0")
	t.Setenv("PATH", dir)

	s := &spec.Spec{}
	s.Spec.Implementation = []spec.Implementation{
		{Tool: "lkifake-new", Priority: 10, Requires: "lkifake-new >= 3.0"},
		{Tool: "lkifake-old", Priority: 5, Requires: "lkifake-old >= 1.0", TestedAgainst: []string{"lkifake-old 1.x"}},
	}
	sel, err := SelectImplementation(s, nil)
	if err != nil {
		t.Fatal(err)
	}
	if sel.Impl.Tool != "lkifake-old" {
		t.Errorf("selected %s, want lkifake-old (lkifake-new 2.9.0 fails requires >= 3.0)", sel.Impl.Tool)
	}
	if len(sel.Warnings) != 0 {
		t.Errorf("tested version produced warnings: %v", sel.Warnings)
	}

	// With only the too-old implementation, selection fails and says why.
	s.Spec.Implementation = s.Spec.Implementation[:1]
	_, err = SelectImplementation(s, nil)
	if err == nil || !strings.Contains(err.Error(), `requires "lkifake-new >= 3.0", found 2.9.0`) {
		t.Errorf("err = %v, want the requires rejection", err)
	}
}

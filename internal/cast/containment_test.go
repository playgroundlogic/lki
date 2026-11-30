package cast_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/playgroundlogic/lki/internal/cast"
)

// Tests for #6: containment compares whole path components.

func TestIsWithinDir(t *testing.T) {
	cases := []struct {
		path, root string
		want       bool
	}{
		{"/x/ws", "/x/ws", true},
		{"/x/ws/", "/x/ws", true},
		{"/x/ws/a/b", "/x/ws", true},
		{"/x/ws/a", "/x/ws/", true},
		{"/x/ws-other", "/x/ws", false},
		{"/x/ws-other/a", "/x/ws", false},
		{"/x/wsa", "/x/ws", false},
		{"/x", "/x/ws", false},
		{"/anything", "/", true},
		{"/x/ws/../ws-other", "/x/ws", false},
		{"/x/ws", "", false},
		{"", "/x/ws", false},
	}
	for _, c := range cases {
		if got := cast.IsWithinDir(c.path, c.root); got != c.want {
			t.Errorf("IsWithinDir(%q, %q) = %v, want %v", c.path, c.root, got, c.want)
		}
	}
}

func TestStoop_SiblingWithSharedPrefixIsOutsideWorkspace(t *testing.T) {
	plan := compileCastPlan(t, "example1_json_to_yaml.yaml") // workspace /home/scott/src/configs-demo
	c, err := cast.NewCast(plan, cast.Config{
		CastID: "contain", SpecsDir: filepath.Join(repoRoot(t), "specs", "cli"),
		QuillDir: t.TempDir(), Now: func() time.Time { return time.Unix(0, 0) },
	}) // default stub executor: nothing runs
	if err != nil {
		t.Fatal(err)
	}
	write := func(path string) bool {
		t.Helper()
		res, _, err := c.ExecuteStoop("write_file", map[string]any{
			"path": path, "content": "x", "mode": "replace", "atomic": false,
			"encoding": "utf_8", "fsync": false, "create_parents": false,
		})
		if err != nil {
			t.Fatalf("ExecuteStoop(%s): %v", path, err)
		}
		return res.Allowed
	}
	if !write("/home/scott/src/configs-demo/configs/db.yaml") {
		t.Error("write inside the workspace was thwarted")
	}
	for _, p := range []string{
		"/home/scott/src/configs-demo-other/db.yaml",
		"/home/scott/src/configs-demox",
	} {
		if write(p) {
			t.Errorf("write to %s (shares the workspace prefix) was allowed", p)
		}
	}
}

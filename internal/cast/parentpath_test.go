package cast_test

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/playgroundlogic/lki/internal/cast"
)

// write_file with atomic=true also authorizes the parent directory
// ({path.parent}); that path must resolve, not fall back to /unknown.
func TestStoop_AtomicWriteAuthorizesParentDirectory(t *testing.T) {
	plan := compileCastPlan(t, "example1_json_to_yaml.yaml") // workspace /home/scott/src/configs-demo
	c, err := cast.NewCast(plan, cast.Config{
		CastID: "parent", SpecsDir: filepath.Join(repoRoot(t), "specs", "cli"),
		QuillDir: t.TempDir(), Now: func() time.Time { return time.Unix(0, 0) },
	})
	if err != nil {
		t.Fatal(err)
	}
	write := func(path string) cast.StoopResult {
		t.Helper()
		res, _, err := c.ExecuteStoop("write_file", map[string]any{
			"path": path, "content": "a: 1\n", "mode": "create_new", "atomic": true,
			"encoding": "utf_8", "fsync": false, "create_parents": false,
		})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}

	in := write("/home/scott/src/configs-demo/configs/api.yaml")
	if !in.Allowed {
		t.Fatalf("atomic write inside the workspace was thwarted: %s", in.ThwartReason)
	}
	sawParent := false
	for _, d := range in.QuillEntry.PDPDecisions {
		if strings.Contains(d.CedarRequest.Resource, "/unknown") {
			t.Errorf("capability path fell back to /unknown: %+v", d.CedarRequest)
		}
		if strings.HasSuffix(d.CedarRequest.Resource, `configs-demo/configs"`) {
			sawParent = true
		}
	}
	if !sawParent {
		t.Error("no PDP query for the parent directory")
	}

	if out := write("/home/scott/src/configs-demo-other/api.yaml"); out.Allowed {
		t.Error("atomic write outside the workspace was allowed")
	}
}

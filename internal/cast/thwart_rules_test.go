package cast_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/playgroundlogic/lki/internal/cast"
	"github.com/playgroundlogic/lki/internal/flightplan"
)

// A plan with thwart rules continues on a matching "continue" thwart and
// recalls on an "abort" one, also after a YAML round trip (#60).
func TestThwartRules_ContinueAndAbort(t *testing.T) {
	plan := compileCastPlan(t, "example1_json_to_yaml.yaml") // network: deny
	plan.Recall.AbortOnThwartedStoop = []flightplan.ThwartRule{
		{Match: "Network::*", Then: "abort"},
		{Match: "Filesystem::*", Then: "continue"},
	}
	data, err := flightplan.EmitCastPlan(plan, flightplan.EmitYAML)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "plan.yaml")
	os.WriteFile(path, data, 0o644)
	loaded, err := cast.LoadCastPlan(path)
	if err != nil {
		t.Fatal(err)
	}

	for name, p := range map[string]*flightplan.CastPlan{"compiled": plan, "loaded from YAML": loaded} {
		c, err := cast.NewCast(p, cast.Config{
			CastID: "rules", SpecsDir: filepath.Join(repoRoot(t), "specs", "cli"),
			QuillDir: t.TempDir(), Now: func() time.Time { return time.Unix(0, 0) },
		})
		if err != nil {
			t.Fatal(err)
		}
		res, recall, err := c.ExecuteStoop("write_file", map[string]any{
			"path": "/home/scott/src/configs-demo-other/x.yaml", "content": "a: 1\n", "mode": "replace",
			"atomic": false, "encoding": "utf_8", "fsync": false, "create_parents": false,
		})
		if err != nil || res.Allowed {
			t.Fatalf("%s: write outside the workspace: allowed=%v err=%v", name, res.Allowed, err)
		}
		if recall != "" {
			t.Errorf("%s: Filesystem thwart recalled (%s), want continue", name, recall)
		}
		res, recall, err = c.ExecuteStoop("fetch_url", map[string]any{"url": "https://api.example.com/v1"})
		if err != nil || res.Allowed {
			t.Fatalf("%s: fetch with network denied: allowed=%v err=%v", name, res.Allowed, err)
		}
		if recall != cast.RecallThwartedStoop {
			t.Errorf("%s: Network thwart recall = %q, want thwarted_stoop", name, recall)
		}
	}
}

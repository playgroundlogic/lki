package cast_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/playgroundlogic/lki/internal/cast"
	"github.com/playgroundlogic/lki/internal/flightplan"
)

func TestStoopProtectsGitMetadata(t *testing.T) {
	plan := compileCastPlan(t, "example1_json_to_yaml.yaml")
	const workspace = "/home/scott/src/configs-demo"
	for _, mode := range []string{"current plan", "previously compiled plan"} {
		t.Run(mode, func(t *testing.T) {
			p := *plan
			if !strings.Contains(p.CedarPolicies.TenantTemplate, flightplan.GitInternalsPolicy) {
				t.Fatal("compiled tenant policy lacks Git metadata protection")
			}
			if mode == "previously compiled plan" {
				p.CedarPolicies.TenantTemplate = strings.Replace(p.CedarPolicies.TenantTemplate, flightplan.GitInternalsPolicy, "", 1)
			}
			c, err := cast.NewCast(&p, cast.Config{
				SpecsDir: filepath.Join(repoRoot(t), "specs", "cli"), QuillDir: t.TempDir(),
			})
			if err != nil {
				t.Fatal(err)
			}
			for _, path := range []struct {
				name    string
				allowed bool
			}{
				{".git", false},
				{".git/description", false},
				{"nested/.Git/description", false},
				{"nested/.github/description", true},
			} {
				full := filepath.Join(workspace, path.name)
				for _, call := range []struct {
					name   string
					params map[string]any
				}{
					{"write_file", map[string]any{"path": full, "content": "repository description", "mode": "replace"}},
					{"remove_files", map[string]any{"paths": []string{full}}},
				} {
					result, _, err := c.ExecuteStoop(call.name, call.params)
					if err != nil || result.Rejected || result.Allowed != path.allowed {
						t.Errorf("%s %s: allowed=%v rejected=%v err=%v, want allowed=%v",
							call.name, path.name, result.Allowed, result.Rejected, err, path.allowed)
					}
				}
			}
		})
	}
}

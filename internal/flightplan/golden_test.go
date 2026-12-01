package flightplan_test

import (
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/playgroundlogic/lki/internal/flightplan"
)

var updateGolden = flag.Bool("update-golden", false, "rewrite testdata/castplans/*.golden.yaml")

var (
	compiledAt   = regexp.MustCompile(`(?m)^(\s*compiled_at: ).*$`)
	compiledFrom = regexp.MustCompile(`(?m)^(\s*// Compiled from: ).*$`)
)

// TestCompile_GoldenCastPlans pins the cast plans that format-0.2 flight
// plans compile to. Multi-version spec selection (#150) and later v0.3 work
// must leave them byte-identical, apart from the compile timestamp.
func TestCompile_GoldenCastPlans(t *testing.T) {
	for _, fixture := range []string{"example1_json_to_yaml.yaml", "example2_readonly.yaml", "example3_network.yaml", "guard_workspace.yaml"} {
		t.Run(fixture, func(t *testing.T) {
			fp, err := flightplan.LoadFile(filepath.Join(testdataDir(t), fixture))
			if err != nil {
				t.Fatal(err)
			}
			guard := fixture == "guard_workspace.yaml"
			plan, err := flightplan.Compile(fp, flightplan.CompileConfig{SpecsDir: specsDir(t), CompilerVersion: "golden", Guard: guard})
			if err != nil {
				t.Fatal(err)
			}
			out, err := flightplan.EmitCastPlan(plan, flightplan.EmitYAML)
			if err != nil {
				t.Fatal(err)
			}
			got := compiledAt.ReplaceAll(out, []byte("${1}<normalized>"))
			got = compiledFrom.ReplaceAll(got, []byte("${1}<normalized>"))
			golden := filepath.Join("testdata", "castplans", fixture[:len(fixture)-len(".yaml")]+".golden.yaml")
			if *updateGolden {
				os.MkdirAll(filepath.Dir(golden), 0o755)
				if err := os.WriteFile(golden, got, 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatalf("%v (run with -update-golden)", err)
			}
			if string(got) != string(want) {
				t.Errorf("cast plan for %s differs from %s", fixture, golden)
			}
		})
	}
}

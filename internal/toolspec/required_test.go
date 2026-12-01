package toolspec_test

import (
	"path/filepath"
	"runtime"
	"sort"
	"testing"

	"github.com/playgroundlogic/lki/internal/spec"
	"github.com/playgroundlogic/lki/internal/toolspec"
)

// The tool schema's required list must match what the resolver requires:
// parameters that are not optional and have no default (#67).
func TestSchemaRequiredMatchesResolverRule(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	specs, err := spec.LoadDir(filepath.Join(filepath.Dir(file), "..", "..", "specs", "cli"))
	if err != nil {
		t.Fatal(err)
	}
	if len(specs) == 0 {
		t.Fatal("no specs loaded")
	}
	for _, s := range specs {
		var want []string
		for _, p := range s.Spec.Signature.Inputs {
			if !p.Optional && p.Default == nil {
				want = append(want, p.Name)
			}
		}
		sort.Strings(want)
		got := append([]string(nil), toolspec.BuildSchema(s).Required...)
		sort.Strings(got)
		if len(got) != len(want) {
			t.Errorf("%s: required %v, want %v", s.Spec.Intent, got, want)
			continue
		}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("%s: required %v, want %v", s.Spec.Intent, got, want)
				break
			}
		}
		for _, p := range s.Spec.Signature.Inputs {
			if p.Default != nil {
				if prop := toolspec.BuildSchema(s).Properties[p.Name]; prop.Default == nil {
					t.Errorf("%s.%s: default dropped from the property", s.Spec.Intent, p.Name)
				}
			}
		}
	}
}

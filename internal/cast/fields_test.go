package cast

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/playgroundlogic/lki/internal/semantics"
	"github.com/playgroundlogic/lki/internal/spec"
	"github.com/playgroundlogic/lki/internal/types"
)

// Differential test (#152): for every shipped v2.0.0 spec relabelled as
// format 0.3 and every documented example, the grammar-based evaluator
// must build the same policy queries as the frozen v0.2 helpers, except
// where v0.2 is known to be wrong.
func TestV03FieldsMatchV02OnShippedExamples(t *testing.T) {
	saved := spec.SupportedFormatVersions
	spec.SupportedFormatVersions = append(append([]string(nil), saved...), "0.3")
	t.Cleanup(func() { spec.SupportedFormatVersions = saved })
	root := filepath.Join("..", "..")
	reg, err := types.Load(root, "0.3")
	if err != nil {
		t.Fatal(err)
	}
	principal := pdpPrincipal{principalID: "p", labels: []string{}, workingDir: "/ws", sessionID: "s"}
	files, _ := filepath.Glob(filepath.Join(root, "specs", "cli", "*", "v2.0.0.yaml"))
	compared := 0
	for _, f := range files {
		b, _ := os.ReadFile(f)
		p := filepath.Join(t.TempDir(), filepath.Base(filepath.Dir(f))+".yaml")
		os.WriteFile(p, []byte(strings.Replace(string(b), `lki_version: "0.2"`, `lki_version: "0.3"`, 1)), 0o644)
		s, err := spec.LoadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		cs, err := semantics.Compile(s, reg)
		if err != nil {
			t.Fatalf("%s: %v", s.Spec.Intent, err)
		}
		for i, ex := range s.Spec.Examples {
			params := withDefaults(s, ex.Intent)
			if err := spec.NormalizeNetworkValues(s, params); err != nil {
				continue
			}
			old, oldErr := buildPDPQueriesWith(s, params, principal, "c", v02Fields{params})
			neu, newErr := buildPDPQueriesWith(s, params, principal, "c", &v03Fields{spec: cs, input: params})
			name := fmt.Sprintf("%s#%d", s.Spec.Intent, i)
			if (oldErr != nil) != (newErr != nil) {
				t.Errorf("%s: v0.2 err %v, v0.3 err %v", name, oldErr, newErr)
				continue
			}
			if !reflect.DeepEqual(summarize(old), summarize(neu)) {
				t.Errorf("%s:\n v0.2 %v\n v0.3 %v", name, summarize(old), summarize(neu))
			}
			compared++
		}
	}
	if compared < 20 {
		t.Errorf("compared only %d examples", compared)
	}
}

func withDefaults(s *spec.Spec, in map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range in {
		out[k] = v
	}
	for _, p := range s.Spec.Signature.Inputs {
		if _, ok := out[p.Name]; !ok && p.Default != nil {
			out[p.Name] = p.Default
		}
	}
	return out
}

func summarize(qs []PDPQuery) []string {
	var out []string
	for _, q := range qs {
		out = append(out, fmt.Sprintf("%s %s %s", q.CapabilitySource, q.Query.Action, q.Query.Resource.ID))
	}
	return out
}

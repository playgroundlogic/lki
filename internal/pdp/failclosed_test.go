package pdp_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	cedar "github.com/cedar-policy/cedar-go"

	"github.com/playgroundlogic/lki/internal/pdp"
)

// Tests for #40: a forbid whose condition cannot be evaluated denies.

func query(action string, ctx map[string]any) pdp.Query {
	return pdp.Query{
		Principal: pdp.Entity{Type: "Lki::Principal", ID: "p"},
		Action:    action,
		Resource:  pdp.Entity{Type: "Lki::FilePath", ID: "/r"},
		Context:   ctx,
	}
}

func TestEvaluate_ForbidErrorFailsClosed(t *testing.T) {
	ps, err := pdp.LoadPolicies(`
permit (principal, action, resource);
forbid (principal, action == Lki::Action::"Network::Outbound", resource)
when { context.timeout_bound > 300 };
`)
	if err != nil {
		t.Fatal(err)
	}
	act := `Lki::Action::"Network::Outbound"`
	cases := []struct {
		name         string
		ctx          map[string]any
		allowed      bool
		failedClosed bool
	}{
		{"attribute absent", map[string]any{}, false, true},
		{"within bound", map[string]any{"timeout_bound": int64(100)}, true, false},
		{"over bound", map[string]any{"timeout_bound": int64(400)}, false, false},
	}
	for _, c := range cases {
		d, err := pdp.Evaluate(nil, ps, query(act, c.ctx))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if d.Allowed != c.allowed || d.FailedClosed != c.failedClosed {
			t.Errorf("%s: allowed=%v failedClosed=%v, want %v/%v (diagnostics %v)",
				c.name, d.Allowed, d.FailedClosed, c.allowed, c.failedClosed, d.Diagnostics)
		}
		if c.failedClosed && len(d.DeterminingPolicies) != 1 {
			t.Errorf("%s: determining policies %v, want the errored forbid", c.name, d.DeterminingPolicies)
		}
	}
}

func TestEvaluate_PermitErrorStillDenies(t *testing.T) {
	ps, _ := pdp.LoadPolicies(`permit (principal, action, resource) when { context.ok };`)
	d, err := pdp.Evaluate(nil, ps, query(`Lki::Action::"Filesystem::Read"`, map[string]any{}))
	if err != nil {
		t.Fatal(err)
	}
	if d.Allowed || d.FailedClosed {
		t.Errorf("errored permit: allowed=%v failedClosed=%v, want a plain deny", d.Allowed, d.FailedClosed)
	}
}

var actionScope = regexp.MustCompile(`action\s*==\s*(Lki::Action::"[^"]+")`)

// TestShippedForbidsFailClosed takes every forbid in the v2.0.0
// projections, pairs it with permit-all, and evaluates a request whose
// principal and resource carry no attributes and whose context is empty.
// Every one must deny.
func TestShippedForbidsFailClosed(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join(repoRoot(t), "projections", "*", "v2.0.0", "policies.cedar"))
	checked := 0
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		set, err := cedar.NewPolicySetFromBytes(f, data)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		for id, p := range set.All() {
			if p.Effect() != cedar.Forbid {
				continue
			}
			text := string(p.MarshalCedar())
			m := actionScope.FindStringSubmatch(text)
			if m == nil {
				t.Errorf("%s %s: no `action ==` scope to target; extend this test", filepath.Base(filepath.Dir(filepath.Dir(f))), id)
				continue
			}
			ps, err := pdp.LoadPolicies("permit (principal, action, resource);\n" + text)
			if err != nil {
				t.Fatalf("%s: %v", id, err)
			}
			d, err := pdp.Evaluate(nil, ps, query(m[1], map[string]any{}))
			if err != nil {
				t.Fatal(err)
			}
			intent := filepath.Base(filepath.Dir(filepath.Dir(f)))
			if d.Allowed {
				t.Errorf("%s %s allowed a request with every attribute absent:\n%s", intent, id, text)
			}
			if strings.Contains(text, "when") && !d.FailedClosed {
				t.Errorf("%s %s: denied, but not by failing closed (diagnostics %v)", intent, id, d.Diagnostics)
			}
			checked++
		}
	}
	if checked == 0 {
		t.Fatal("no forbid policies found in projections")
	}
	t.Logf("%d shipped forbid policies checked", checked)
}

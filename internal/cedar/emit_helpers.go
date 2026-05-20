package cedar

import (
	"fmt"
	"strings"

	"github.com/playgroundlogic/lki/internal/projection"
)

// EmitSinglePolicy renders one policy declaration to Cedar text.
// Used by the flight plan compiler to accumulate individual policies.
func EmitSinglePolicy(p projection.PolicyDecl) string {
	var b strings.Builder
	if p.Comment != "" {
		for _, line := range strings.Split(p.Comment, "\n") {
			fmt.Fprintf(&b, "// %s\n", line)
		}
	}
	emitPolicy(&b, p)
	return b.String()
}

// EmitBaseline renders only the TIER 2 (baseline) policies for one spec.
// Used by the flight plan compiler to build per-intent baselines.
func EmitBaseline(ps *projection.PolicySet) string {
	if len(ps.Base) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "// Baseline policies for %s@%s\n", ps.Intent, ps.Version)
	for _, p := range ps.Base {
		b.WriteString("\n")
		if p.Comment != "" {
			for _, line := range strings.Split(p.Comment, "\n") {
				fmt.Fprintf(&b, "// %s\n", line)
			}
		}
		emitPolicy(&b, p)
	}
	return b.String()
}

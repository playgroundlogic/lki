package cedar

import (
	"fmt"
	"strings"

	"github.com/playgroundlogic/lki/internal/projection"
)

// EmitPDPQuery renders a pdp-query.yaml for one spec's projection.
// The output is a documentation template showing the PDP request shapes
// for a representative scenario. Values use placeholders for runtime-
// specific data (session IDs, paths, timestamps).
func EmitPDPQuery(schema *projection.Schema, ps *projection.PolicySet) string {
	var b strings.Builder

	fmt.Fprintf(&b, "# Runtime PDP query shape for %s@%s\n", schema.SpecName, schema.SpecVersion)
	fmt.Fprintf(&b, "# LKI format version: %s\n", schema.FormatVersion)
	b.WriteString("#\n")
	b.WriteString("# This file documents the Cedar request shapes produced by the resolver\n")
	b.WriteString("# for a representative invocation of this intent. See Chapter 11 for the\n")
	b.WriteString("# full resolver pipeline.\n")
	b.WriteString("\n")

	// Representative invocation
	b.WriteString("# ============================================================================\n")
	fmt.Fprintf(&b, "# Scenario: Representative %s invocation\n", schema.SpecName)
	b.WriteString("# ============================================================================\n")
	b.WriteString("\n")

	b.WriteString("intent:\n")
	fmt.Fprintf(&b, "  name: %s\n", schema.SpecName)
	fmt.Fprintf(&b, "  version: %q\n", schema.SpecVersion)
	b.WriteString("  parameters: {} # see spec signature for parameter shapes\n")
	b.WriteString("\n")

	b.WriteString("principal:\n")
	b.WriteString("  id: \"agent-session-<id>\"\n")
	b.WriteString("  labels: [\"developer\"]\n")
	b.WriteString("  working_dir: \"/home/agent/workspace\"\n")
	b.WriteString("  session_id: \"sess-<id>\"\n")
	b.WriteString("\n")

	// PDP request shapes per action
	for i, a := range schema.Actions {
		b.WriteString("# ============================================================================\n")
		fmt.Fprintf(&b, "# PDP request shape: %s\n", a.Name)
		b.WriteString("# ============================================================================\n")
		b.WriteString("\n")
		fmt.Fprintf(&b, "pdp_request_%d:\n", i+1)
		b.WriteString("  principal: Lki::Principal::\"<agent-session-id>\"\n")
		fmt.Fprintf(&b, "  action: Lki::Action::%q\n", a.Name)
		fmt.Fprintf(&b, "  resource: Lki::%s::\"<resource-id>\"\n", a.ResourceEntity)
		b.WriteString("  context:\n")

		for _, c := range a.Context {
			switch c.Type {
			case "String":
				fmt.Fprintf(&b, "    %s: \"<value>\"\n", c.Name)
			case "Bool":
				fmt.Fprintf(&b, "    %s: false\n", c.Name)
			case "Long":
				fmt.Fprintf(&b, "    %s: 0\n", c.Name)
			default:
				fmt.Fprintf(&b, "    %s: null\n", c.Name)
			}
		}
		b.WriteString("\n")
	}

	b.WriteString("# ============================================================================\n")
	b.WriteString("# Intent-level atomicity (Chapter 9.5)\n")
	b.WriteString("# ============================================================================\n")
	b.WriteString("#\n")
	b.WriteString("# All PDP requests above must return Allow for the intent to proceed.\n")
	b.WriteString("# Any Deny fails the intent atomically with a structured error.\n")
	b.WriteString("#\n")
	fmt.Fprintf(&b, "# Total PDP queries per invocation: %d (one per expanded capability)\n", len(schema.Actions))

	return b.String()
}

// actionCountForQuery returns the number of PDP queries this spec
// would generate per invocation (one per expanded capability).
func actionCountForQuery(schema *projection.Schema) int {
	_ = strings.Contains // unused import guard
	return len(schema.Actions)
}

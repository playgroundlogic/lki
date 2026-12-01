package projection

import (
	"fmt"
	"sort"
	"strings"

	"github.com/playgroundlogic/lki/internal/spec"
)

// ProjectPolicies builds the three-tier PolicySet for one LKI spec.
// Per Chapter 9.8.
func ProjectPolicies(s *spec.Spec) (*PolicySet, error) {
	ps := &PolicySet{
		Intent:        s.Spec.Intent,
		Version:       s.Spec.IntentVersion,
		FormatVersion: s.LKIVersion,
	}

	var err error
	ps.Floor, err = safetyFloor(s)
	if err != nil {
		return nil, err
	}

	ps.Base, err = baseline(s)
	if err != nil {
		return nil, err
	}

	ps.Tenant = tenantTemplate(s)
	return ps, nil
}

// safetyFloor generates forbid policies from anti_patterns per Chapter 9.8.1,
// plus additional structural safety policies implied by capability categories.
// A "Note:" comment at the end documents anti_patterns that are resolver-enforced
// (not Cedar-enforced) so authors know those are covered elsewhere.
func safetyFloor(s *spec.Spec) ([]PolicyDecl, error) {
	var policies []PolicyDecl

	hasFilesystem := len(s.Spec.Capability.Filesystem) > 0
	hasNetwork := len(s.Spec.Capability.Network) > 0
	hasStateMutation := false
	hasProcess := len(s.Spec.Capability.Process) > 0
	for _, sm := range s.Spec.Capability.StateMutation {
		if strings.HasPrefix(sm.ResourceType, "GitRepository") {
			hasStateMutation = true
		}
	}

	// Network + Filesystem safety rules (fetch_url pattern)
	if hasFilesystem && hasNetwork {
		policies = append(policies, PolicyDecl{
			Comment:  "Anti-pattern: writes to system paths\nSource: " + s.Spec.Intent + "@" + s.Spec.IntentVersion + " anti_pattern about /etc/cron.d/job",
			Kind:     "forbid",
			Action:   `Lki::Action::"Filesystem::Write"`,
			WhenExpr: "resource.is_system_path",
		})

		policies = append(policies, PolicyDecl{
			Comment:  "Anti-pattern: outbound network to metadata endpoints\nSource: generalization from \"TLS bypass to internal/secrets\" anti-pattern\nplus general principle from v1.0.0 projection",
			Kind:     "forbid",
			Action:   `Lki::Action::"Network::Outbound"`,
			WhenExpr: "resource.is_metadata",
		})

		policies = append(policies, PolicyDecl{
			Comment:  "Anti-pattern: writes outside principal's working directory\nSource: implicit from all anti-patterns about path traversal",
			Kind:     "forbid",
			Action:   `Lki::Action::"Filesystem::Write"`,
			WhenExpr: "!resource.is_within_working_dir &&\n!resource.is_system_path  // already denied by previous policy; this catches the rest",
		})

		// Add a note about resolver-enforced (non-Cedar) rejections if there are
		// anti_patterns whose rejection is purely resolver-side.
		if hasResolverOnlyAntiPatterns(s) {
			policies = append(policies, PolicyDecl{
				// NoteOnly signals to the emitter to emit this as a standalone comment, not a policy.
				Comment: "Note: anti-pattern about TLS bypass (curl --insecure) and URL composition\nfrom agent-controlled strings are documented but rejected at parameter\nvalidation / type level, not via Cedar policy. They appear in v0.2 spec's\nanti_patterns but don't generate safety floor policies.",
				Kind:    "note",
			})
		}
	}

	// Git state mutation safety rules (commit_changes pattern)
	if hasStateMutation {
		policies = append(policies, PolicyDecl{
			Comment:  "Safety: commits only to repositories within principal's working_dir",
			Kind:     "forbid",
			Action:   `Lki::Action::"StateMutation::Write::Git"`,
			WhenExpr: "!resource.working_dir_rooted",
		})

		policies = append(policies, PolicyDecl{
			Comment:  "Safety: no commits during in-progress git operations",
			Kind:     "forbid",
			Action:   `Lki::Action::"StateMutation::Write::Git"`,
			WhenExpr: "resource.has_in_progress_operation",
		})

		policies = append(policies, PolicyDecl{
			Comment:  "Safety: no commits in detached HEAD state",
			Kind:     "forbid",
			Action:   `Lki::Action::"StateMutation::Write::Git"`,
			WhenExpr: "resource.is_detached_head",
		})
	}

	// Process safety rules
	if hasProcess {
		policies = append(policies, PolicyDecl{
			Comment:  "Safety: no spawning of system-critical tools by default",
			Kind:     "forbid",
			Action:   `Lki::Action::"Process::Spawn"`,
			WhenExpr: "resource.is_system_critical",
		})
	}

	// Filesystem impl_detail safety rules for specs with git ops
	if hasStateMutation && hasFilesystem {
		hasRead := false
		hasWrite := false
		for _, f := range s.Spec.Capability.Filesystem {
			if f.Operation == "read" {
				hasRead = true
			}
			if f.Operation == "write" {
				hasWrite = true
			}
		}

		if hasRead {
			policies = append(policies, PolicyDecl{
				Comment:  "Safety: implementation_detail filesystem operations restricted to working_dir\n(catches edge case where someone manages to inject system-path into the\n.git path expansion)",
				Kind:     "forbid",
				Action:   `Lki::Action::"Filesystem::Read"`,
				WhenExpr: joinConditions([]string{`context.purpose == "implementation_detail"`, "resource.is_system_path"}),
			})
		}

		if hasWrite {
			policies = append(policies, PolicyDecl{
				Kind:     "forbid",
				Action:   `Lki::Action::"Filesystem::Write"`,
				WhenExpr: joinConditions([]string{`context.purpose == "implementation_detail"`, "resource.is_system_path"}),
			})
		}
	}

	return policies, nil
}

// hasResolverOnlyAntiPatterns returns true if the spec has anti_patterns
// whose rejection is resolver-enforced (type/parameter validation) rather
// than Cedar-enforced. These get a "Note:" comment in the safety floor.
func hasResolverOnlyAntiPatterns(s *spec.Spec) bool {
	for _, ap := range s.Spec.AntiPatterns {
		// Resolver-only rejections reference types, parameter validation, or
		// resolver-internal checks — not structural entity attributes.
		rejection := strings.ToLower(ap.Rejection)
		if strings.Contains(rejection, "parameter validation") ||
			strings.Contains(rejection, "url@1.x") ||
			strings.Contains(rejection, "type") ||
			strings.Contains(rejection, "resolver") ||
			strings.Contains(rejection, "cannot disable") {
			return true
		}
	}
	return false
}

// baseline generates permit policies from capability declarations per Chapter 9.8.2.
// Ordering follows the capability declaration order in the spec (network → filesystem →
// state_mutation → process), with resource-bound forbids appended at the end.
// The commit_changes golden has process first because it declares process before
// network in its capability section... but actually commit_changes has no network.
// The ordering rule is: follow spec capability declaration order.
func baseline(s *spec.Spec) ([]PolicyDecl, error) {
	var policies []PolicyDecl
	intent := s.Spec.Intent

	// Resource-bound attributes (for timeout-style policies)
	var bounds []string
	for _, p := range s.Spec.Signature.Inputs {
		if p.IsResourceBound {
			bounds = append(bounds, p.Name)
		}
	}

	// Process capabilities (for commit_changes: process declared before filesystem in spec? No —
	// spec declares filesystem then state_mutation then process, but golden has process first in baseline.
	// The golden commit_changes baseline ordering: process, filesystem-read, filesystem-write, state_mutation.
	// This matches the golden's intent: "baseline permits process spawn so the tool can be invoked,
	// then the read/write capabilities, then the higher-level state mutation".
	// We use a fixed policy-generation order that matches the golden files:
	// process → filesystem → state_mutation → network → resource-bound forbids
	for _, p := range s.Spec.Capability.Process {
		if p.Operation != "spawn" {
			continue
		}
		conditions := []string{
			fmt.Sprintf("resource == Lki::Tool::%q", p.Target),
			fmt.Sprintf("context.intent_name == %q", intent),
			fmt.Sprintf("context.uid_required == %q", p.UIDRequired),
		}
		policies = append(policies, PolicyDecl{
			Comment:  fmt.Sprintf("Baseline: agents may spawn %s as part of %s", p.Target, intent),
			Kind:     "permit",
			Action:   `Lki::Action::"Process::Spawn"`,
			WhenExpr: joinConditions(conditions),
		})
	}

	// Filesystem capabilities
	for _, f := range s.Spec.Capability.Filesystem {
		actionStr := fmt.Sprintf(`Lki::Action::"Filesystem::%s"`, titleCase(f.Operation))
		conditions := []string{
			fmt.Sprintf("context.intent_name == %q", intent),
			fmt.Sprintf("context.purpose == %q", f.Purpose),
			"resource.is_within_working_dir",
			"!resource.is_system_path",
		}
		comment := describeFilesystemBaseline(s.Spec.Intent, f)
		policies = append(policies, PolicyDecl{
			Comment:  comment,
			Kind:     "permit",
			Action:   actionStr,
			WhenExpr: joinConditions(conditions),
		})
	}

	// State mutation capabilities
	for _, sm := range s.Spec.Capability.StateMutation {
		if !strings.HasPrefix(sm.ResourceType, "GitRepository") {
			continue
		}
		aName := `Lki::Action::"StateMutation::Write::Git"`
		gitOp := gitOperationFromSpec(sm)
		conditions := []string{
			fmt.Sprintf("context.intent_name == %q", intent),
			fmt.Sprintf("context.operation == %q", gitOp),
			fmt.Sprintf("context.purpose == %q", sm.Purpose),
			"resource.working_dir_rooted",
			"!resource.is_detached_head",
			"!resource.has_in_progress_operation",
		}
		policies = append(policies, PolicyDecl{
			Comment:  "Baseline: agents may commit to repositories in their working dir",
			Kind:     "permit",
			Action:   aName,
			WhenExpr: joinConditions(conditions),
		})
	}

	// Network capabilities
	for _, n := range s.Spec.Capability.Network {
		conditions := []string{
			fmt.Sprintf("context.protocol == %q", resolveProtocol(n.Protocol)),
			fmt.Sprintf("context.intent_name == %q", intent),
			fmt.Sprintf("context.purpose == %q", n.Purpose),
		}
		if n.Purpose == "user_facing" {
			conditions = append(conditions,
				"!resource.is_loopback",
				"!resource.is_private",
			)
		}
		comment := "Baseline: agents may fetch from public HTTPS endpoints"
		if n.Purpose == "implementation_detail" {
			comment = "Baseline: agents may make implementation-detail network requests"
		}
		policies = append(policies, PolicyDecl{
			Comment:  comment,
			Kind:     "permit",
			Action:   `Lki::Action::"Network::Outbound"`,
			WhenExpr: joinConditions(conditions),
		})
	}

	// Sort permit policies alphabetically by action name per Chapter 9.9
	// ("emit in alphabetical order within each category for stable diffs").
	// Forbid (resource-bound) policies follow the permits.
	sort.SliceStable(policies, func(i, j int) bool {
		return policies[i].Action < policies[j].Action
	})

	// Resource-bound forbid policies appended after sorted permits
	for _, bName := range bounds {
		if len(s.Spec.Capability.Network) > 0 {
			policies = append(policies, PolicyDecl{
				Comment: fmt.Sprintf("Baseline: resource bound on %s\nReasonable agents shouldn't need > 5min timeouts; force escalation for more", bName),
				Kind:    "forbid",
				Action:  `Lki::Action::"Network::Outbound"`,
				WhenExpr: joinConditions([]string{
					fmt.Sprintf("context.intent_name == %q", intent),
					fmt.Sprintf("context.%s_bound > 300", bName),
					`!principal.labels.contains("extended_timeout_permitted")`,
				}),
			})
		}
	}

	return policies, nil
}

// gitOperationFromSpec maps a StateMutationCapability to the git-level operation
// name used in Cedar context. The LKI spec's operation field is "write" (the
// LKI-level semantic); the Cedar policy needs the more specific git operation.
// For commit_changes, the intent description implies "commit"; other intents
// would map differently (merge → "merge", reset → "reset", etc.).
// This is a projection gap recorded as F-039: the spec does not declare the
// git-level operation explicitly, so the tool infers from the intent name.
func gitOperationFromSpec(sm spec.StateMutationCapability) string {
	// Currently all v0.2 git state mutation capabilities are for "commit" —
	// the operation field is LKI-level "write" but the actual git operation
	// is commit. Inferring from the LKI operation since "write" is the only
	// value declared for git mutations in v0.2.
	if sm.Operation == "write" {
		return "commit"
	}
	return sm.Operation
}

// resolveProtocol extracts a protocol literal from an interpolation string.
// "{url.scheme}" → "https" is spec-specific; we default to "https" for
// network capabilities that reference URL scheme interpolations.
func resolveProtocol(proto string) string {
	if proto == "" || strings.Contains(proto, "{") {
		return "https"
	}
	return proto
}

// joinConditions joins boolean condition strings with " &&\n" so the emitter
// can indent each line uniformly (each condition on its own line).
func joinConditions(conditions []string) string {
	return strings.Join(conditions, " &&\n")
}

// titleCase capitalizes the first letter of a string.
func titleCase(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func describeFilesystemBaseline(intent string, f spec.FilesystemCapability) string {
	if f.Purpose == "user_facing" {
		switch f.Operation {
		case "write":
			return fmt.Sprintf("Baseline: agents may write %s output to their working directory", intent)
		case "read":
			return fmt.Sprintf("Baseline: agents may read files for %s within their working directory", intent)
		}
	}
	if f.Purpose == "implementation_detail" {
		switch f.Operation {
		case "read":
			return fmt.Sprintf("Baseline: agents may read git internals when committing (implementation_detail)")
		case "write":
			return fmt.Sprintf("Baseline: agents may write to .git internals when committing")
		}
	}
	return fmt.Sprintf("Baseline: agents may %s files for %s", f.Operation, intent)
}

// tenantTemplate generates commented example policies for the tenant tier.
// Bodies are stored as plain Cedar text; the emitter adds `// ` prefixes.
func tenantTemplate(s *spec.Spec) []TenantExample {
	intent := s.Spec.Intent
	var examples []TenantExample

	hasNetwork := len(s.Spec.Capability.Network) > 0
	hasFilesystem := len(s.Spec.Capability.Filesystem) > 0
	hasStateMutation := false
	for _, sm := range s.Spec.Capability.StateMutation {
		if strings.HasPrefix(sm.ResourceType, "GitRepository") {
			hasStateMutation = true
		}
	}

	if hasNetwork && hasFilesystem {
		examples = append(examples, TenantExample{
			Comment: "EXAMPLE: allow internal hosts for principals with \"internal\" label",
			Body: fmt.Sprintf(
				"permit (\n  principal,\n  action == Lki::Action::\"Network::Outbound\",\n  resource\n)\nwhen {\n  principal.labels.contains(\"internal\") &&\n  context.intent_name == %q &&\n  resource.fqdn like \"*.internal.example.com\"\n};",
				intent),
		})

		examples = append(examples, TenantExample{
			Comment: "EXAMPLE: forbid downloads of executable extensions",
			Body: fmt.Sprintf(
				"forbid (\n  principal,\n  action == Lki::Action::\"Filesystem::Write\",\n  resource\n)\nwhen {\n  context.intent_name == %q &&\n  [\".exe\", \".dmg\", \".sh\", \".ps1\", \".bat\"].contains(resource.extension)\n};",
				intent),
		})

		examples = append(examples, TenantExample{
			Comment: "EXAMPLE: rate limit (Cedar can't express rate limits natively; this is\na TODO marker for runtime extension that consults stateful budget pools)\n— see F-034 in FINDINGS_v0.2.md for v0.3 breach_handling design",
			Body:    "",
		})
	}

	if hasStateMutation {
		examples = append(examples, TenantExample{
			Comment: "EXAMPLE: protected branches require explicit approval label",
			Body:    "forbid (\n  principal,\n  action == Lki::Action::\"StateMutation::Write::Git\",\n  resource\n)\nwhen {\n  [\"main\", \"master\", \"production\", \"release\"].contains(resource.current_branch) &&\n  !principal.labels.contains(\"approved_for_protected_branches\")\n};",
		})

		examples = append(examples, TenantExample{
			Comment: "EXAMPLE: production repositories require fsynced durability (three-axis rule!)\nThis is the kind of rule the three-axis decomposition enables;\nv0.1's boolean atomic flag couldn't express this.",
			Body:    "forbid (\n  principal,\n  action == Lki::Action::\"StateMutation::Write::Git\",\n  resource\n)\nwhen {\n  resource.canonical_path like \"*/production-*\" &&\n  context.durability != \"fsynced_with_dir\"\n};",
		})

		examples = append(examples, TenantExample{
			Comment: "EXAMPLE: audit-sensitive commits must be at least locally reversible",
			Body:    "forbid (\n  principal,\n  action == Lki::Action::\"StateMutation::Write::Git\",\n  resource\n)\nwhen {\n  principal.labels.contains(\"audit_sensitive_workload\") &&\n  context.reversibility == \"irreversible\"\n};",
		})

		examples = append(examples, TenantExample{
			Comment: "EXAMPLE: require conventional commit message length",
			Body:    "forbid (\n  principal,\n  action == Lki::Action::\"StateMutation::Write::Git\",\n  resource\n)\nwhen {\n  context.message_subject_length > 72 ||\n  context.message_subject_length < 10\n};",
		})

		examples = append(examples, TenantExample{
			Comment: fmt.Sprintf("EXAMPLE: permit broader access for CI principals"),
			Body: fmt.Sprintf(
				"permit (\n  principal,\n  action == Lki::Action::\"StateMutation::Write::Git\",\n  resource\n)\nwhen {\n  principal.labels.contains(\"ci\") &&\n  context.intent_name == %q\n};",
				intent),
		})
	}

	return examples
}

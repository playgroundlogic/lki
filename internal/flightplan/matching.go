package flightplan

import (
	"fmt"
	"strings"

	"github.com/playgroundlogic/lki/internal/spec"
)

// MatchResult is the outcome of checking whether a spec's capabilities
// are satisfied by a flight plan's declared scope.
type MatchResult struct {
	Included bool   // true → include in active policy set
	Reason   string // human-readable explanation
}

// MatchSpec checks whether all of s's capability requirements can be
// satisfied by the flight plan's scope. The match is conservative:
// when in doubt, the spec does NOT fit (safer to deny than to permit
// something not explicitly authorized).
//
// Matching rules per format/flight-plan/v0.1/FLIGHT_PLAN_FORMAT.md §scope:
//
//	Filesystem (read/write/delete/execute):
//	  Satisfied when scope.workspace is declared. The workspace grants
//	  all filesystem operations on files within the workspace path tree.
//	  (format/flight-plan/v0.1/FLIGHT_PLAN_FORMAT.md: "The agent may read, write,
//	  delete, and execute files within this path and its descendants.")
//
//	Network (outbound):
//	  Satisfied when scope.network.outbound.permit contains a rule that
//	  covers the spec's declared host/port/protocol, OR when
//	  outbound.default == "permit_all". A spec with network.outbound
//	  capability that has no matching network permit is OMITTED.
//
//	Process (spawn):
//	  Satisfied when scope.process.permit contains the target tool name.
//	  If scope.process is absent (the default deny), no process.spawn
//	  capability is satisfied. Exception: commit_changes uses git as a
//	  process spawn but the git scope subsumes it (see StateMutation rule).
//
//	StateMutation (git):
//	  Satisfied when scope.git is declared. The git scope permits commits
//	  to the declared repository. A spec with state_mutation.git that
//	  has no git scope declared is OMITTED.
//
//	Compute:
//	  Always satisfied. Compute capabilities are bounded at runtime via
//	  budget; the flight plan does not need to explicitly permit them.
//	  (format/flight-plan/v0.1/FLIGHT_PLAN_FORMAT.md §budget)
//
//	AccessGrant:
//	  Treated as filesystem-equivalent: satisfied when workspace is declared
//	  and the operation affects paths within the workspace.
func MatchSpec(s *spec.Spec, fp *FlightPlan) MatchResult {
	cap := s.Spec.Capability

	// Check each capability category. If any is unsatisfied, omit the spec.

	// ── Filesystem ────────────────────────────────────────────────────────────
	// format/flight-plan/v0.1/FLIGHT_PLAN_FORMAT.md §workspace:
	// workspace grants read, write, delete, execute on all paths within it.
	if len(cap.Filesystem) > 0 && fp.Scope.Workspace == "" {
		return MatchResult{
			Included: false,
			Reason:   "workspace not declared (filesystem capabilities require scope.workspace)",
		}
	}
	if fp.Scope.Mode == "read_only" {
		for i, f := range cap.Filesystem {
			if f.Operation != "read" {
				return MatchResult{
					Included: false,
					Reason:   fmt.Sprintf("scope.mode is read_only; filesystem[%d] is a %s", i, f.Operation),
				}
			}
		}
		if len(cap.StateMutation) > 0 {
			return MatchResult{Included: false, Reason: "scope.mode is read_only; the intent mutates state"}
		}
	}

	// ── Network ───────────────────────────────────────────────────────────────
	// format/flight-plan/v0.1/FLIGHT_PLAN_FORMAT.md §network: default deny.
	// A network capability is satisfied only if an explicit permit matches
	// or the default is permit_all.
	if len(cap.Network) > 0 {
		for i, netCap := range cap.Network {
			if netCap.Direction != "outbound" {
				// Inbound not supported in v0.1 flight plans
				return MatchResult{
					Included: false,
					Reason:   fmt.Sprintf("network[%d]: inbound network capabilities are not supported in flight plan v0.1", i),
				}
			}
			if !networkCapSatisfied(netCap, fp) {
				return MatchResult{
					Included: false,
					Reason:   "network outbound not permitted (scope.network is deny or no matching outbound.permit rule)",
				}
			}
		}
	}

	// ── Process ───────────────────────────────────────────────────────────────
	// format/flight-plan/v0.1/FLIGHT_PLAN_FORMAT.md §process: default deny.
	// Exception: if a spec has both state_mutation.git and process.spawn(git),
	// the git scope subsumes the process.spawn — the spec is included when
	// scope.git is declared, even without explicit scope.process.
	if len(cap.Process) > 0 {
		for _, procCap := range cap.Process {
			if !processCapSatisfied(procCap, fp, cap) {
				return MatchResult{
					Included: false,
					Reason: fmt.Sprintf("process.spawn(%s) not permitted (scope.process.permit does not include %q and scope.git does not subsume it)",
						procCap.Target, procCap.Target),
				}
			}
		}
	}

	// ── StateMutation ─────────────────────────────────────────────────────────
	// format/flight-plan/v0.1/FLIGHT_PLAN_FORMAT.md §git: scope.git required for
	// StateMutation::Write::Git capabilities.
	if len(cap.StateMutation) > 0 {
		for i, smCap := range cap.StateMutation {
			if !stateMutationSatisfied(smCap, fp) {
				return MatchResult{
					Included: false,
					Reason:   fmt.Sprintf("state_mutation[%d] (resource_type: %s) not permitted: no matching scope declaration", i, smCap.ResourceType),
				}
			}
		}
	}

	// ── AccessGrant ───────────────────────────────────────────────────────────
	// Access grants (chmod, chown) are treated as filesystem-equivalent.
	// Satisfied when workspace is declared.
	if len(cap.AccessGrant) > 0 && fp.Scope.Workspace == "" {
		return MatchResult{
			Included: false,
			Reason:   "workspace not declared (access_grant capabilities require scope.workspace)",
		}
	}

	// ── Compute ───────────────────────────────────────────────────────────────
	// Compute capabilities are always satisfied; bounded by budget at runtime.
	// No check needed.

	return MatchResult{Included: true, Reason: "capability_satisfied_by_scope"}
}

// networkCapSatisfied returns true if a network.outbound capability is
// covered by the flight plan's scope.network declarations.
func networkCapSatisfied(netCap spec.NetworkCapability, fp *FlightPlan) bool {
	if fp.Scope.Network == nil {
		return false // default deny
	}
	ob := fp.Scope.Network.Outbound
	if ob == nil {
		return false
	}
	if ob.Default == "permit_all" {
		return true
	}
	// Check each permit rule for a match against the capability's declared
	// host/port/protocol. Since these may be interpolation strings like
	// "{url.host}", we match permissively: if the spec uses interpolation
	// and there is at least one permit rule, we include the spec (the
	// runtime enforces the actual host check via Cedar policy).
	if len(ob.Permit) == 0 {
		return false
	}
	capHost := netCap.Host
	capProtocol := netCap.Protocol

	// If the spec uses interpolations, any permit rule satisfies it at
	// compile time (Cedar enforces at runtime).
	if strings.Contains(capHost, "{") || strings.Contains(capProtocol, "{") {
		return true
	}

	// Literal host/protocol: check for a matching permit
	for _, p := range ob.Permit {
		if hostMatches(p.Host, capHost) && protocolMatches(p.Protocol, capProtocol) {
			return true
		}
	}
	return false
}

// processCapSatisfied returns true if a process.spawn capability is
// permitted by the flight plan's scope.
//
// Two subsumption exceptions avoid requiring explicit process permits
// for implementation-detail tool invocations:
//
//  1. Git scope exception: if the spec also declares state_mutation.git,
//     the process.spawn(git) is considered subsumed by the git scope.
//     The operator grants "use git for commits" via scope.git, not by
//     separately permitting the git process. (Chapter 7.4 process
//     capability; format/flight-plan/v0.1/FLIGHT_PLAN_FORMAT.md §process)
//
//  2. Filesystem-implementation exception: if a process.spawn has
//     purpose: implementation_detail AND the spec also declares
//     filesystem capabilities (meaning workspace is satisfied), the
//     workspace scope subsumes the spawn. This covers coreutils like
//     mv, mktemp, chmod used as atomic-write helpers in write_file.
//     See findings/v0.2.md F-035 (shell built-ins as Tool entities)
//     for the format gap this works around.
func processCapSatisfied(procCap spec.ProcessCapability, fp *FlightPlan, cap spec.Capability) bool {
	// Git scope exception: git spawn subsumed by scope.git + state_mutation.git
	if procCap.Target == "git" && fp.Scope.Git != nil {
		for _, sm := range cap.StateMutation {
			if strings.HasPrefix(sm.ResourceType, "GitRepository") {
				return true
			}
		}
	}

	// Filesystem-implementation exception: implementation_detail spawns
	// are subsumed by workspace when the spec also declares filesystem caps.
	if procCap.Purpose == "implementation_detail" && len(cap.Filesystem) > 0 && fp.Scope.Workspace != "" {
		return true
	}

	// Check explicit process permit list
	if fp.Scope.Process == nil {
		return false
	}
	for _, p := range fp.Scope.Process.Permit {
		if p.Tool == procCap.Target {
			return true
		}
	}
	return false
}

// stateMutationSatisfied returns true if a state_mutation capability is
// covered by the flight plan's scope.
//
// Matching rules:
//   - GitRepository mutations require scope.git
//   - FilePath mutations (filesystem-level durability guarantees for writes)
//     are subsumed by scope.workspace — these are write_file's atomic/fsync
//     operations, which are implementation details of filesystem writes
//   - Other mutations require an explicit state_mutations scope entry
func stateMutationSatisfied(smCap spec.StateMutationCapability, fp *FlightPlan) bool {
	// Git mutations require scope.git
	if strings.HasPrefix(smCap.ResourceType, "GitRepository") {
		return fp.Scope.Git != nil
	}

	// FilePath mutations: these are filesystem durability guarantees
	// (atomic rename, fsync) subsumed by workspace.
	if strings.HasPrefix(smCap.ResourceType, "FilePath") && fp.Scope.Workspace != "" {
		return true
	}

	// Other state mutations require an explicit state_mutations scope entry
	for _, sm := range fp.Scope.StateMutations {
		specType := stripTypeVersion(smCap.ResourceType)
		scopeType := stripTypeVersion(sm.ResourceType)
		if specType == scopeType {
			return true
		}
	}
	return false
}

// stripTypeVersion removes @version from a type reference: "GitRepository@1.x" → "GitRepository"
func stripTypeVersion(t string) string {
	if i := strings.Index(t, "@"); i >= 0 {
		return t[:i]
	}
	return t
}

// hostMatches returns true if a permit host pattern matches a spec host.
// Supports exact match and leading-wildcard ("*.example.com").
func hostMatches(pattern, host string) bool {
	if pattern == "*" || pattern == host {
		return true
	}
	if strings.HasPrefix(pattern, "*.") {
		suffix := pattern[1:] // ".example.com"
		return strings.HasSuffix(host, suffix)
	}
	return false
}

// protocolMatches returns true if a permit protocol matches a spec protocol.
// The spec may use an interpolation like "{url.scheme}" — treat as any.
func protocolMatches(permitProto, specProto string) bool {
	if permitProto == "" || specProto == "" {
		return true // absent = match anything
	}
	if strings.Contains(specProto, "{") {
		return true // interpolation — runtime enforces
	}
	return strings.EqualFold(permitProto, specProto)
}

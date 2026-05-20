package validate

import (
	"fmt"
	"strings"

	"github.com/playgroundlogic/lki/internal/spec"
)

// checkCapabilities validates all capability declarations.
// LKI_FORMAT_v0.2.md Chapter 7
func (v *validator) checkCapabilities() Issues {
	var issues Issues
	params := v.declaredParamNames()
	cap := v.s.Spec.Capability

	// Network capabilities — Chapter 7.2
	for i, n := range cap.Network {
		loc := fmt.Sprintf("spec.capability.network[%d]", i)
		issues = append(issues, v.checkCapBase(n.CapabilityBase, loc, params)...)

		if n.Direction == "" {
			issues = append(issues, v.err("Chapter 7.2", fmt.Sprintf("%s: direction is required (outbound|inbound)", loc)))
		} else if n.Direction != "outbound" && n.Direction != "inbound" {
			issues = append(issues, v.err("Chapter 7.2", fmt.Sprintf("%s: direction %q must be outbound or inbound", loc, n.Direction)))
		}
		if n.Host == "" {
			issues = append(issues, v.err("Chapter 7.2", fmt.Sprintf("%s: host is required", loc)))
		}
		if n.Port == "" {
			issues = append(issues, v.err("Chapter 7.2", fmt.Sprintf("%s: port is required", loc)))
		}
		if n.Protocol == "" {
			issues = append(issues, v.err("Chapter 7.2", fmt.Sprintf("%s: protocol is required", loc)))
		} else {
			allowed := map[string]bool{"http": true, "https": true, "tcp": true, "udp": true, "raw": true}
			// Protocol may be an interpolation like "{url.scheme}"; if it contains { skip value check
			if !strings.Contains(n.Protocol, "{") && !allowed[n.Protocol] {
				issues = append(issues, v.err("Chapter 7.2", fmt.Sprintf("%s: protocol %q must be one of: http, https, tcp, udp, raw", loc, n.Protocol)))
			}
		}
	}

	// Filesystem capabilities — Chapter 7.3
	for i, f := range cap.Filesystem {
		loc := fmt.Sprintf("spec.capability.filesystem[%d]", i)
		issues = append(issues, v.checkCapBase(f.CapabilityBase, loc, params)...)

		if f.Operation == "" {
			issues = append(issues, v.err("Chapter 7.3", fmt.Sprintf("%s: operation is required (read|write|delete|execute)", loc)))
		} else {
			allowed := map[string]bool{"read": true, "write": true, "delete": true, "execute": true}
			if !allowed[f.Operation] {
				issues = append(issues, v.err("Chapter 7.3", fmt.Sprintf("%s: operation %q must be one of: read, write, delete, execute", loc, f.Operation)))
			}
		}

		if f.Paths == nil {
			issues = append(issues, v.err("Chapter 7.3", fmt.Sprintf("%s: paths is required", loc)))
		}

		// recursion_safety required when recursive: true
		if isTrue(f.Recursive) {
			if f.RecursionSafety == nil {
				issues = append(issues, v.err("Chapter 7.3", fmt.Sprintf("%s: recursion_safety is required when recursive is true", loc)))
			} else {
				issues = append(issues, v.checkRecursionSafety(f.RecursionSafety, loc)...)
			}
		}
	}

	// Process capabilities — Chapter 7.4
	for i, p := range cap.Process {
		loc := fmt.Sprintf("spec.capability.process[%d]", i)
		issues = append(issues, v.checkCapBase(p.CapabilityBase, loc, params)...)

		if p.Operation == "" {
			issues = append(issues, v.err("Chapter 7.4", fmt.Sprintf("%s: operation is required (spawn|signal|kill)", loc)))
		} else {
			allowed := map[string]bool{"spawn": true, "signal": true, "kill": true}
			if !allowed[p.Operation] {
				issues = append(issues, v.err("Chapter 7.4", fmt.Sprintf("%s: operation %q must be one of: spawn, signal, kill", loc, p.Operation)))
			}
		}
		if p.Target == "" {
			issues = append(issues, v.err("Chapter 7.4", fmt.Sprintf("%s: target is required", loc)))
		}
		if p.Operation == "spawn" && p.UIDRequired == "" {
			issues = append(issues, v.err("Chapter 7.4", fmt.Sprintf("%s: uid_required is required for spawn operations", loc)))
		} else if p.UIDRequired != "" {
			allowed := map[string]bool{"current": true, "root": true, "declared": true}
			if !allowed[p.UIDRequired] {
				issues = append(issues, v.err("Chapter 7.4", fmt.Sprintf("%s: uid_required %q must be one of: current, root, declared", loc, p.UIDRequired)))
			}
		}
	}

	// State mutation capabilities — Chapter 7.5
	for i, sm := range cap.StateMutation {
		loc := fmt.Sprintf("spec.capability.state_mutation[%d]", i)
		issues = append(issues, v.checkCapBase(sm.CapabilityBase, loc, params)...)

		if sm.Operation == "" {
			issues = append(issues, v.err("Chapter 7.5", fmt.Sprintf("%s: operation is required (write|append|delete|update)", loc)))
		} else {
			allowed := map[string]bool{"write": true, "append": true, "delete": true, "update": true}
			if !allowed[sm.Operation] {
				issues = append(issues, v.err("Chapter 7.5", fmt.Sprintf("%s: operation %q must be one of: write, append, delete, update", loc, sm.Operation)))
			}
		}
		if sm.ResourceType == "" {
			issues = append(issues, v.err("Chapter 7.5", fmt.Sprintf("%s: resource_type is required", loc)))
		} else {
			issues = append(issues, v.checkTypeRef(sm.ResourceType, loc+".resource_type")...)
		}
		if sm.ResourceIdentifier == "" {
			issues = append(issues, v.err("Chapter 7.5", fmt.Sprintf("%s: resource_identifier is required", loc)))
		}
		if sm.Visibility == "" {
			issues = append(issues, v.err("Chapter 7.5", fmt.Sprintf("%s: visibility is required", loc)))
		} else {
			allowed := map[string]bool{"immediate": true, "rename_atomic": true, "transactional": true}
			if !allowed[sm.Visibility] {
				issues = append(issues, v.err("Chapter 7.5", fmt.Sprintf("%s: visibility %q must be one of: immediate, rename_atomic, transactional", loc, sm.Visibility)))
			}
		}
		if sm.Durability == "" {
			issues = append(issues, v.err("Chapter 7.5", fmt.Sprintf("%s: durability is required", loc)))
		} else {
			allowed := map[string]bool{"in_memory": true, "committed": true, "fsynced": true, "fsynced_with_dir": true}
			if !allowed[sm.Durability] {
				issues = append(issues, v.err("Chapter 7.5", fmt.Sprintf("%s: durability %q must be one of: in_memory, committed, fsynced, fsynced_with_dir", loc, sm.Durability)))
			}
		}
		if sm.Reversibility == "" {
			issues = append(issues, v.err("Chapter 7.5", fmt.Sprintf("%s: reversibility is required", loc)))
		} else {
			allowed := map[string]bool{
				"irreversible": true, "reversible_locally": true,
				"reversible_until_remote_sync": true, "undo_via_compensating_action": true,
			}
			if !allowed[sm.Reversibility] {
				issues = append(issues, v.err("Chapter 7.5", fmt.Sprintf("%s: reversibility %q must be one of the four declared values", loc, sm.Reversibility)))
			}
		}
	}

	// Access grant capabilities — Chapter 7.6
	for i, ag := range cap.AccessGrant {
		loc := fmt.Sprintf("spec.capability.access_grant[%d]", i)
		issues = append(issues, v.checkCapBase(ag.CapabilityBase, loc, params)...)

		if ag.Operation == "" {
			issues = append(issues, v.err("Chapter 7.6", fmt.Sprintf("%s: operation is required", loc)))
		} else {
			allowed := map[string]bool{"set_mode": true, "set_owner": true, "grant_capability": true, "revoke_capability": true}
			if !allowed[ag.Operation] {
				issues = append(issues, v.err("Chapter 7.6", fmt.Sprintf("%s: operation %q must be one of: set_mode, set_owner, grant_capability, revoke_capability", loc, ag.Operation)))
			}
		}
		if ag.Resource == "" {
			issues = append(issues, v.err("Chapter 7.6", fmt.Sprintf("%s: resource is required", loc)))
		}
	}

	// Compute capabilities — Chapter 7.7
	validComputeResources := map[string]bool{
		"time": true, "memory": true, "cpu_cores": true, "cpu_seconds": true,
		"tokens": true, "api_calls": true, "gpu_time": true, "gpu_memory": true,
		"network_bandwidth": true, "storage_io_read": true, "storage_io_write": true,
	}
	for i, c := range cap.Compute {
		loc := fmt.Sprintf("spec.capability.compute[%d]", i)
		issues = append(issues, v.checkCapBase(c.CapabilityBase, loc, params)...)

		if c.Resource == "" {
			issues = append(issues, v.err("Chapter 7.7", fmt.Sprintf("%s: resource is required", loc)))
		} else if !validComputeResources[c.Resource] {
			issues = append(issues, v.warn("Chapter 7.7", fmt.Sprintf("%s: resource %q is not in the v0.2 resource class list", loc, c.Resource)))
		}
		if c.Bound == nil {
			issues = append(issues, v.err("Chapter 7.7", fmt.Sprintf("%s: bound is required", loc)))
		}
		if c.CostModel != "" {
			allowed := map[string]bool{
				"none": true, "per_unit_with_provider_pricing": true,
				"flat_fee_per_invocation": true, "tiered_per_unit_with_provider_pricing": true,
			}
			if !allowed[c.CostModel] {
				issues = append(issues, v.err("Chapter 7.7", fmt.Sprintf("%s: cost_model %q must be one of the four declared values", loc, c.CostModel)))
			}
		}
		if (c.CostModel == "per_unit_with_provider_pricing" || c.CostModel == "tiered_per_unit_with_provider_pricing") && c.Provider == "" {
			issues = append(issues, v.err("Chapter 7.7", fmt.Sprintf("%s: provider is required when cost_model involves provider pricing", loc)))
		}
	}

	return issues
}

// checkCapBase validates the shared base fields present on every capability.
// LKI_FORMAT_v0.2.md Chapter 7.1
func (v *validator) checkCapBase(base spec.CapabilityBase, loc string, params map[string]bool) Issues { //nolint:gocritic
	var issues Issues

	if base.Purpose == "" {
		issues = append(issues, v.err("Chapter 7.1", fmt.Sprintf("%s: purpose is required (user_facing|implementation_detail|policy_required)", loc)))
	} else {
		allowed := map[string]bool{"user_facing": true, "implementation_detail": true, "policy_required": true}
		if !allowed[base.Purpose] {
			issues = append(issues, v.err("Chapter 7.1", fmt.Sprintf("%s: purpose %q must be one of: user_facing, implementation_detail, policy_required", loc, base.Purpose)))
		}
	}

	if base.RequiredIf != "" {
		issues = append(issues, v.checkParamRefsInExpression(base.RequiredIf, params, loc+" required_if")...)
	}

	return issues
}

// checkRecursionSafety validates the recursion_safety sub-block.
// LKI_FORMAT_v0.2.md Chapter 7.3
func (v *validator) checkRecursionSafety(rs *spec.RecursionSafety, loc string) Issues {
	var issues Issues
	if rs.CyclePrevention == "" {
		issues = append(issues, v.err("Chapter 7.3", fmt.Sprintf("%s.recursion_safety: cycle_prevention is required", loc)))
	} else {
		allowed := map[string]bool{"required": true, "not_applicable": true}
		if !allowed[rs.CyclePrevention] {
			issues = append(issues, v.err("Chapter 7.3", fmt.Sprintf("%s.recursion_safety: cycle_prevention %q must be required or not_applicable", loc, rs.CyclePrevention)))
		}
	}
	if rs.MaxDepth == nil {
		issues = append(issues, v.err("Chapter 7.3", fmt.Sprintf("%s.recursion_safety: max_depth is required", loc)))
	}
	if rs.VisitedSet == "" {
		issues = append(issues, v.err("Chapter 7.3", fmt.Sprintf("%s.recursion_safety: visited_set is required", loc)))
	} else {
		allowed := map[string]bool{"by_canonical_path": true, "by_inode": true}
		if !allowed[rs.VisitedSet] {
			issues = append(issues, v.err("Chapter 7.3", fmt.Sprintf("%s.recursion_safety: visited_set %q must be by_canonical_path or by_inode", loc, rs.VisitedSet)))
		}
	}
	return issues
}

// isTrue returns true if a capability field value (which may be bool or string)
// represents the literal value true.
func isTrue(v interface{}) bool {
	switch val := v.(type) {
	case bool:
		return val
	case string:
		return val == "true"
	}
	return false
}

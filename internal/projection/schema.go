// Package projection applies the Cedar projection rules from Chapter 9
// of the LKI Format Specification (v0.2).
package projection

import (
	"fmt"
	"strings"

	"github.com/playgroundlogic/lki/internal/spec"
)

// sharedEntities returns the entity declarations that appear in every
// projection: Principal, Host, FilePath. These come from the shared
// type catalog (types/v0.2/entities/); they are inlined per spec per
// Chapter 9.2 since the type catalog files have not yet been extracted
// to individual files.
func sharedEntities() []EntityDecl {
	return []EntityDecl{
		{
			Name: "Principal",
			StructuralAttrs: []AttrDecl{
				{Name: "id", Type: "String"},
				{Name: "labels", Type: "Set<String>"},
				{Name: "working_dir", Type: "String"},
				{Name: "session_id", Type: "String"},
			},
		},
		{
			Name: "Host",
			StructuralAttrs: []AttrDecl{
				{Name: "fqdn", Type: "String"},
			},
			ObservedAttrs: []AttrDecl{
				{Name: "is_loopback", Type: "Bool"},
				{Name: "is_private", Type: "Bool"},
				{Name: "is_metadata", Type: "Bool"},
			},
		},
		{
			Name: "FilePath",
			StructuralAttrs: []AttrDecl{
				{Name: "canonical", Type: "String"},
				{Name: "is_absolute", Type: "Bool"},
				{Name: "extension", Type: "String"},
			},
			ObservedAttrs: []AttrDecl{
				{Name: "is_system_path", Type: "Bool"},
				{Name: "is_within_working_dir", Type: "Bool"},
				{Name: "exists", Type: "Bool"},
				{Name: "is_writable_by_policy", Type: "Bool"},
			},
		},
	}
}

// gitRepositoryEntity returns the GitRepository entity declaration.
// It is projected when any spec declares a state_mutation capability
// with resource_type starting with "GitRepository".
func gitRepositoryEntity() EntityDecl {
	return EntityDecl{
		Name: "GitRepository",
		StructuralAttrs: []AttrDecl{
			{Name: "canonical_path", Type: "String"},
		},
		ObservedAttrs: []AttrDecl{
			{Name: "working_dir_rooted", Type: "Bool"},
			{Name: "current_branch", Type: "String"},
			{Name: "has_uncommitted_changes", Type: "Bool"},
			{Name: "is_detached_head", Type: "Bool"},
			{Name: "has_in_progress_operation", Type: "Bool"},
			{Name: "remote_count", Type: "Long"},
		},
	}
}

// toolEntity returns the Tool entity declaration, projected when any
// spec declares a process capability.
func toolEntity() EntityDecl {
	return EntityDecl{
		Name: "Tool",
		StructuralAttrs: []AttrDecl{
			{Name: "name", Type: "String"},
			{Name: "is_system_critical", Type: "Bool"},
		},
		ObservedAttrs: []AttrDecl{
			{Name: "version_available", Type: "String"},
		},
	}
}

// baseContext returns the context attributes common to every action.
func baseContext() []ContextAttrDecl {
	return []ContextAttrDecl{
		{Name: "intent_name", Type: "String"},
		{Name: "intent_version", Type: "String"},
		{Name: "purpose", Type: "String", Comment: `"user_facing" | "implementation_detail" | "policy_required"`},
	}
}

// resourceBoundContext returns context attributes for each resource-bound
// parameter in the spec (Chapter 9.3.2). Attribute name is <param>_bound.
func resourceBoundContext(s *spec.Spec) []ContextAttrDecl {
	var attrs []ContextAttrDecl
	for _, p := range s.Spec.Signature.Inputs {
		if p.IsResourceBound {
			// Duration@1.x → Long (seconds)
			attrs = append(attrs, ContextAttrDecl{
				Name:    p.Name + "_bound",
				Type:    "Long",
				Comment: fmt.Sprintf("from %s's %s parameter in seconds", s.Spec.Intent, p.Name),
			})
		}
	}
	return attrs
}

// actionName maps a (category, operation, specifier) to the Cedar action
// name per Chapter 9.3 / F-032.
func actionName(category, operation, resourceType string) string {
	switch category {
	case "network":
		switch operation {
		case "outbound":
			return "Network::Outbound"
		case "inbound":
			return "Network::Inbound"
		}
	case "filesystem":
		switch operation {
		case "read":
			return "Filesystem::Read"
		case "write":
			return "Filesystem::Write"
		case "delete":
			return "Filesystem::Delete"
		case "execute":
			return "Filesystem::Execute"
		}
	case "process":
		switch operation {
		case "spawn":
			return "Process::Spawn"
		case "signal":
			return "Process::Signal"
		case "kill":
			return "Process::Kill"
		}
	case "state_mutation":
		// operation is always "write"; specifier comes from resource_type
		// "GitRepository@1.x" → "Git"
		class := resourceClassFromType(resourceType)
		return "StateMutation::Write::" + class
	case "access_grant":
		switch operation {
		case "set_mode":
			return "AccessGrant::SetMode"
		case "set_owner":
			return "AccessGrant::SetOwner"
		case "grant_capability":
			return "AccessGrant::GrantCapability"
		case "revoke_capability":
			return "AccessGrant::RevokeCapability"
		}
	case "compute":
		switch operation {
		case "bounded_time":
			return "Compute::BoundedTime"
		case "bounded_memory":
			return "Compute::BoundedMemory"
		}
	}
	return strings.ToUpper(category[:1]) + category[1:] + "::" + strings.ToUpper(operation[:1]) + operation[1:]
}

// resourceClassFromType extracts the Cedar resource class specifier from
// a resource_type string like "GitRepository@1.x".
func resourceClassFromType(resourceType string) string {
	base := resourceType
	if i := strings.Index(base, "@"); i >= 0 {
		base = base[:i]
	}
	// GitRepository → Git
	// EmailAccount → Email
	// Database → Database
	known := map[string]string{
		"GitRepository": "Git",
		"EmailAccount":  "Email",
		"Database":      "Database",
	}
	if k, ok := known[base]; ok {
		return k
	}
	return base
}

// resourceEntityForAction returns the Cedar entity type used as the
// resource for a given action (Chapter 9.2.1 / F-028).
func resourceEntityForAction(name string) string {
	switch {
	case strings.HasPrefix(name, "Network::"):
		return "Host"
	case strings.HasPrefix(name, "Filesystem::"):
		return "FilePath"
	case strings.HasPrefix(name, "Process::"):
		return "Tool"
	case strings.HasPrefix(name, "StateMutation::Write::Git"):
		return "GitRepository"
	case strings.HasPrefix(name, "StateMutation::Write::Email"):
		return "EmailAccount"
	case strings.HasPrefix(name, "StateMutation::Write::Database"):
		return "Database"
	default:
		return "Principal" // fallback; should not occur in v0.2
	}
}

// contextForAction returns the full context schema for a Cedar action,
// given the action name and any resource-bound parameters.
func contextForAction(name string, resourceBounds []ContextAttrDecl) []ContextAttrDecl {
	base := baseContext()
	var specific []ContextAttrDecl

	switch {
	case strings.HasPrefix(name, "Network::"):
		specific = []ContextAttrDecl{
			{Name: "port", Type: "Long"},
			{Name: "protocol", Type: "String", Comment: `"http" | "https" | "tcp" | "udp" | "raw"`},
		}

	case strings.HasPrefix(name, "Filesystem::"):
		specific = []ContextAttrDecl{
			{Name: "recursive", Type: "Bool"},
			{Name: "follow_symlinks", Type: "Bool"},
		}

	case strings.HasPrefix(name, "Process::"):
		specific = []ContextAttrDecl{
			{Name: "uid_required", Type: "String", Comment: `"current" | "root" | "declared"`},
			{Name: "arg_count", Type: "Long"},
		}

	case strings.HasPrefix(name, "StateMutation::Write::Git"):
		specific = []ContextAttrDecl{
			{Name: "operation", Type: "String", Comment: `"commit", "merge", "rebase", "reset", "push"`},
			{Name: "visibility", Type: "String", Comment: `"immediate" | "rename_atomic" | "transactional"`},
			{Name: "durability", Type: "String", Comment: `"in_memory" | "committed" | "fsynced" | "fsynced_with_dir"`},
			{Name: "reversibility", Type: "String", Comment: `"irreversible" | "reversible_locally" | "reversible_until_remote_sync" | "undo_via_compensating_action"`},
			// Git-specific attributes (Chapter 9.7 extension for commit_changes)
			{Name: "message_subject_length", Type: "Long"},
			{Name: "files_affected_count", Type: "Long"},
		}

	case strings.HasPrefix(name, "AccessGrant::"):
		specific = []ContextAttrDecl{
			{Name: "granted_capability", Type: "String"},
		}

	case strings.HasPrefix(name, "Compute::"):
		specific = []ContextAttrDecl{
			{Name: "bound_value", Type: "Long"},
		}
	}

	result := make([]ContextAttrDecl, 0, len(base)+len(specific)+len(resourceBounds))
	result = append(result, base...)
	result = append(result, specific...)
	result = append(result, resourceBounds...)
	return result
}

// ProjectSchema builds the in-memory Schema from one parsed LKI spec.
// Per Chapter 9, each spec may contribute entity types and action types;
// the per-spec schema is the subset needed by that spec (used for the
// self-contained per-spec golden files in projections/).
func ProjectSchema(s *spec.Spec) (*Schema, error) {
	schema := &Schema{
		SpecName:      s.Spec.Intent,
		SpecVersion:   s.Spec.IntentVersion,
		FormatVersion: s.LKIVersion,
	}

	bounds := resourceBoundContext(s)

	// Determine which entities are needed by this spec.
	needHost := len(s.Spec.Capability.Network) > 0
	needFilePath := len(s.Spec.Capability.Filesystem) > 0 || needHost // Host-implied? No; but FilePath needs to be in schema when fs caps present
	needGitRepo := false
	needTool := len(s.Spec.Capability.Process) > 0
	for _, sm := range s.Spec.Capability.StateMutation {
		if strings.HasPrefix(sm.ResourceType, "GitRepository") {
			needGitRepo = true
		}
	}

	// Emit entities in golden-file order: Principal, Host (if needed),
	// FilePath (if needed), GitRepository (if needed), Tool (if needed).
	// fetch_url golden has: Principal, Host, FilePath
	// commit_changes golden has: Principal, FilePath, GitRepository, Tool (no Host)
	shared := sharedEntities()                           // [Principal, Host, FilePath]
	schema.Entities = append(schema.Entities, shared[0]) // Principal always present
	if needHost {
		schema.Entities = append(schema.Entities, shared[1]) // Host
	}
	if needFilePath {
		schema.Entities = append(schema.Entities, shared[2]) // FilePath
	}
	if needGitRepo {
		schema.Entities = append(schema.Entities, gitRepositoryEntity())
	}
	if needTool {
		schema.Entities = append(schema.Entities, toolEntity())
	}

	// Collect action types from capability declarations, deduplicated.
	seen := map[string]bool{}
	addAction := func(name string) {
		if seen[name] {
			return
		}
		seen[name] = true
		schema.Actions = append(schema.Actions, ActionDecl{
			Name:           name,
			ResourceEntity: resourceEntityForAction(name),
			Context:        contextForAction(name, bounds),
		})
	}

	for _, n := range s.Spec.Capability.Network {
		addAction(actionName("network", n.Direction, ""))
	}
	for _, f := range s.Spec.Capability.Filesystem {
		addAction(actionName("filesystem", f.Operation, ""))
	}
	for _, sm := range s.Spec.Capability.StateMutation {
		addAction(actionName("state_mutation", sm.Operation, sm.ResourceType))
	}
	for _, p := range s.Spec.Capability.Process {
		addAction(actionName("process", p.Operation, ""))
	}
	for _, ag := range s.Spec.Capability.AccessGrant {
		addAction(actionName("access_grant", ag.Operation, ""))
	}
	for _, c := range s.Spec.Capability.Compute {
		addAction(actionName("compute", c.Resource, ""))
	}

	return schema, nil
}

// Package spec parses and validates LKI intent specifications.
package spec

import (
	"gopkg.in/yaml.v3"
)

// Spec is the top-level structure of an LKI intent specification (the
// content of a .yaml file under specs/cli/<intent>/v<N>.0.0.yaml).
type Spec struct {
	LKIVersion string `yaml:"lki_version"`
	Spec       Body   `yaml:"spec"`

	// Path is the file the spec was loaded from. Populated by LoadFile;
	// empty when constructed in memory. Not serialized.
	Path string `yaml:"-"`
}

// Body contains all fields under the top-level `spec` key. This mirrors
// the v0.2 format structure (LKI_FORMAT.md Chapter 3-4).
type Body struct {
	Intent              string                          `yaml:"intent"`
	IntentVersion       string                          `yaml:"intent_version"`
	Description         string                          `yaml:"description"`
	Signature           Signature                       `yaml:"signature"`
	Behavior            string                          `yaml:"behavior"`
	Constraints         Constraints                     `yaml:"constraints"`
	Capability          Capability                      `yaml:"capability"`
	ResolverConstraints map[string][]ResolverConstraint `yaml:"resolver_constraints,omitempty"`
	InternalBehaviors   map[string][]InternalBehavior   `yaml:"internal_behaviors,omitempty"`
	Implementation      []Implementation                `yaml:"implementation"`
	Examples            []Example                       `yaml:"examples,omitempty"`
	AntiPatterns        []AntiPattern                   `yaml:"anti_patterns,omitempty"`
	Types               map[string]PerSpecType          `yaml:"types,omitempty"`
}

// Signature describes the intent's parameters and output type.
type Signature struct {
	Inputs []Parameter `yaml:"inputs"`
	Output Output      `yaml:"output"`
}

// Parameter is a single input parameter declaration.
type Parameter struct {
	Name            string `yaml:"name"`
	Type            string `yaml:"type"`
	Optional        bool   `yaml:"optional,omitempty"`
	Default         any    `yaml:"default,omitempty"`
	Constraint      string `yaml:"constraint,omitempty"`
	Description     string `yaml:"description,omitempty"`
	IsResourceBound bool   `yaml:"is_resource_bound,omitempty"`
}

// Output describes the intent's output type and pagination mode.
type Output struct {
	Type      string `yaml:"type"`
	Schema    string `yaml:"schema,omitempty"`
	Streaming string `yaml:"streaming,omitempty"` // "bounded" | "paginated" | "streamed"
	ItemType  string `yaml:"item_type,omitempty"`
}

// Constraints contains parameter and cross-parameter constraint declarations.
// Both lists are required by the format spec but may be empty.
type Constraints struct {
	ParameterConstraints      []ParameterConstraint      `yaml:"parameter_constraints"`
	CrossParameterConstraints []CrossParameterConstraint `yaml:"cross_parameter_constraints"`
}

// ParameterConstraint applies to a single parameter.
type ParameterConstraint struct {
	Parameter string `yaml:"parameter"`
	Rule      string `yaml:"rule"`
}

// CrossParameterConstraint applies across multiple parameters.
type CrossParameterConstraint struct {
	Description string `yaml:"description"`
	Rule        string `yaml:"rule"`
}

// Capability holds the capability declarations grouped by category.
// Each category is independently optional; an absent category means
// the intent declares no capabilities of that kind.
type Capability struct {
	Network       []NetworkCapability       `yaml:"network,omitempty"`
	Filesystem    []FilesystemCapability    `yaml:"filesystem,omitempty"`
	Process       []ProcessCapability       `yaml:"process,omitempty"`
	StateMutation []StateMutationCapability `yaml:"state_mutation,omitempty"`
	AccessGrant   []AccessGrantCapability   `yaml:"access_grant,omitempty"`
	Compute       []ComputeCapability       `yaml:"compute,omitempty"`
}

// capabilityBase holds fields common to all capability categories.
// Embedded into the concrete capability types via yaml inline tag.
type capabilityBase struct {
	Purpose     string `yaml:"purpose"`               // "user_facing" | "implementation_detail" | "policy_required"
	Description string `yaml:"description,omitempty"`
	RequiredIf  string `yaml:"required_if,omitempty"` // optional expression
}

// NetworkCapability declares an outbound or inbound network access.
type NetworkCapability struct {
	capabilityBase `yaml:",inline"`
	Direction      string `yaml:"direction"` // "outbound" | "inbound"
	Host           string `yaml:"host"`      // interpolation producing host
	Port           string `yaml:"port"`      // interpolation producing port (string in YAML; resolves to int)
	Protocol       string `yaml:"protocol"`  // interpolation producing protocol
}

// FilesystemCapability declares filesystem access of a given operation.
// Paths and Recursive use `any` because they may be either literal
// YAML values OR interpolation strings; downstream type-switches at use.
type FilesystemCapability struct {
	capabilityBase  `yaml:",inline"`
	Operation       string           `yaml:"operation"` // "read" | "write" | "delete" | "execute"
	Paths           any              `yaml:"paths"`
	Recursive       any              `yaml:"recursive,omitempty"`       // bool literal or "{interpolation}"
	FollowSymlinks  any              `yaml:"follow_symlinks,omitempty"` // bool literal or "{interpolation}"
	Canonical       bool             `yaml:"canonical,omitempty"`
	RecursionSafety *RecursionSafety `yaml:"recursion_safety,omitempty"`
}

// RecursionSafety declares cycle prevention and depth bounds for
// recursive filesystem capabilities.
type RecursionSafety struct {
	CyclePrevention string `yaml:"cycle_prevention"` // "required" | "not_applicable"
	MaxDepth        any    `yaml:"max_depth"`        // int OR string "unbounded"
	VisitedSet      string `yaml:"visited_set"`      // "by_canonical_path" | "by_inode"
}

// ProcessCapability declares process spawn, signal, or kill.
type ProcessCapability struct {
	capabilityBase `yaml:",inline"`
	Operation      string `yaml:"operation"` // "spawn" | "signal" | "kill"
	Target         string `yaml:"target"`    // tool name; must be in Tool registry
	UIDRequired    string `yaml:"uid_required,omitempty"`
}

// StateMutationCapability declares a higher-level state mutation with
// the three-axis semantics from Chapter 7.5.
type StateMutationCapability struct {
	capabilityBase     `yaml:",inline"`
	Operation          string `yaml:"operation"`
	ResourceType       string `yaml:"resource_type"`       // e.g. "GitRepository@1.x"
	ResourceIdentifier string `yaml:"resource_identifier"` // interpolation
	Visibility         string `yaml:"visibility"`          // "immediate" | "rename_atomic" | "transactional"
	Durability         string `yaml:"durability"`          // "in_memory" | "committed" | "fsynced" | "fsynced_with_dir"
	Reversibility      string `yaml:"reversibility"`       // 4 values; see Chapter 7.5.1
}

// AccessGrantCapability declares capability grants such as mode bits.
type AccessGrantCapability struct {
	capabilityBase    `yaml:",inline"`
	Operation         string `yaml:"operation"` // "set_mode" | "set_owner" | "grant_capability" | "revoke_capability"
	Resource          string `yaml:"resource"`
	GrantedCapability string `yaml:"granted_capability"`
}

// ComputeCapability declares bounded compute resource consumption.
// Uses the resource-based model from Chapter 7.7 (v0.2 revision).
type ComputeCapability struct {
	capabilityBase `yaml:",inline"`
	Resource       string `yaml:"resource"` // "time" | "memory" | "tokens" | "api_calls" | etc.
	Bound          any    `yaml:"bound"`
	CostModel      string `yaml:"cost_model,omitempty"`
	Provider       string `yaml:"provider,omitempty"`
}

// ResolverConstraint is a non-Cedar check enforced by the resolver
// before any PDP query. The YAML key under resolver_constraints names
// the constraint category (e.g. pattern_complexity, encoding_validation).
type ResolverConstraint struct {
	Parameter string `yaml:"parameter"`
	Rule      string `yaml:"rule"`
	Reason    string `yaml:"reason"`
}

// InternalBehavior documents side behaviors the intent performs that
// aren't direct capability uses (hooks, retries, cache lookups).
type InternalBehavior struct {
	Description              string `yaml:"description"`
	ControllableViaParameter bool   `yaml:"controllable_via_parameter"`
	PolicyRelevance          string `yaml:"policy_relevance"`
}

// Implementation declares one concrete tool-based implementation of
// the intent. Multiple implementations are permitted; the resolver
// picks based on priority and availability (Chapter 8.6).
type Implementation struct {
	Tool             string               `yaml:"tool"`
	Priority         int                  `yaml:"priority"`
	Requires         string               `yaml:"requires"`
	TestedAgainst    []string             `yaml:"tested_against,omitempty"`
	WorkingDirectory string               `yaml:"working_directory,omitempty"`
	Template         yaml.Node            `yaml:"template"` // string OR cases-structured (Chapter 6.5)
	ParameterMapping map[string]yaml.Node `yaml:"parameter_mapping,omitempty"`
	Notes            string               `yaml:"notes,omitempty"`
	Limitations      []string             `yaml:"limitations,omitempty"`
}

// Example pairs an intent invocation with the command the resolver
// should produce. Serves four purposes (documentation, few-shot,
// policy tests, Tool-SI training) per Chapter 13.1.
type Example struct {
	Description     string         `yaml:"description"`
	Intent          map[string]any `yaml:"intent"`
	ExpectedCommand string         `yaml:"expected_command"`
	Notes           string         `yaml:"notes,omitempty"`
}

// AntiPattern documents a known bad usage and how it's rejected.
// Used for safety floor policy generation (Chapter 9.8.1) and for
// documentation/test coverage of enforcement layers.
type AntiPattern struct {
	Bad       string `yaml:"bad"`
	Reason    string `yaml:"reason"`
	Rejection string `yaml:"rejection"`
}

// PerSpecType is a type declared inline in a spec's `types:` section.
// Used when a type is referenced only by one spec; types used by 2+
// specs migrate to the shared registry under types/v0.<n>/.
type PerSpecType struct {
	TypeVersion          string                   `yaml:"type_version"`
	StructuralAttributes map[string]TypeAttribute `yaml:"structural_attributes,omitempty"`
	ObservedAttributes   map[string]TypeAttribute `yaml:"observed_attributes,omitempty"`
}

// TypeAttribute is one attribute declared on a per-spec or shared type.
type TypeAttribute struct {
	Type        string `yaml:"type"`
	Description string `yaml:"description,omitempty"`
}

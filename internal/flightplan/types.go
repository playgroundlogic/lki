package flightplan

// FlightPlan is the parsed and validated content of a flight plan YAML file.
// Field names match the YAML keys in format/flight-plan/v0.1/FLIGHT_PLAN_FORMAT.md.
type FlightPlan struct {
	// Versioning
	FlightPlanVersion  string `yaml:"flight_plan_version"`
	RequiresLKIVersion string `yaml:"requires_lki_version"`

	// Identity
	Quarry   string `yaml:"quarry"`
	Bird     string `yaml:"bird"`
	Falconer string `yaml:"falconer"`

	// Authorization scope
	Scope Scope `yaml:"scope"`

	// Resource budgets
	Budget Budget `yaml:"budget"`

	// Recall triggers
	Recall Recall `yaml:"recall"`

	// Operator-supplied metadata
	Metadata *Metadata `yaml:"metadata,omitempty"`

	// Path is the file the plan was loaded from. Not serialized.
	Path string `yaml:"-"`

	// WorkspaceOverride is the directory OverrideWorkspace put in place of
	// the declared scope.workspace, recorded in the cast plan's
	// compiled_from because flight_plan_sha256 covers the file as written.
	// Not serialized.
	WorkspaceOverride string `yaml:"-"`
}

// Scope declares which resources the agent may touch.
// format/flight-plan/v0.1/FLIGHT_PLAN_FORMAT.md §scope
type Scope struct {
	// Workspace is the root filesystem path the agent may operate within.
	// Grants read, write, delete, and execute on all files under this path,
	// or only read when Mode is "read_only". Required for any filesystem
	// capability. A relative path resolves against the flight plan file's
	// directory when the plan is loaded with LoadFile.
	Workspace string `yaml:"workspace,omitempty"`

	// Mode is "read_write" (the default) or "read_only". A read-only cast
	// includes only intents whose filesystem capabilities are all reads, and
	// its policies forbid filesystem writes and deletes.
	Mode string `yaml:"mode,omitempty"`

	// Git declares git-specific scope. Absent means no commits permitted.
	Git *GitScope `yaml:"git,omitempty"`

	// Network declares network access scope. Absent or "deny" means no
	// outbound connections permitted (default: deny).
	Network *NetworkScope `yaml:"network,omitempty"`

	// Process declares permitted tool spawns. Absent means no process
	// spawns permitted (default: deny).
	Process *ProcessScope `yaml:"process,omitempty"`

	// StateMutations declares additional higher-level state mutations.
	StateMutations []StateMutationScope `yaml:"state_mutations,omitempty"`
}

// GitScope is the git-specific portion of scope.
type GitScope struct {
	// Repo is the path to the git repository. Defaults to Scope.Workspace.
	Repo string `yaml:"repo,omitempty"`

	// Branch is the permitted branch for commits. Defaults to current branch.
	Branch string `yaml:"branch,omitempty"`

	// Push: if true, outbound network access to the git remote is permitted.
	Push bool `yaml:"push,omitempty"`

	// CommitOnly: if true, no branch creation, merging, rebasing, etc.
	CommitOnly bool `yaml:"commit_only,omitempty"`
}

// NetworkScope declares network access permissions.
type NetworkScope struct {
	// Outbound declares permitted outbound connections. Absent means deny all.
	Outbound *NetworkOutbound `yaml:"outbound,omitempty"`

	// Inbound is not supported in v0.1; reserved for future use.
	Inbound *NetworkInbound `yaml:"inbound,omitempty"`
}

// NetworkOutbound is the set of permitted outbound network connections.
type NetworkOutbound struct {
	Permit  []NetworkPermit `yaml:"permit,omitempty"`
	Default string          `yaml:"default,omitempty"` // "deny" | "permit_all"
}

// NetworkPermit is one permitted outbound connection rule.
type NetworkPermit struct {
	Host     string `yaml:"host"`     // hostname or wildcard
	Port     string `yaml:"port"`     // int or "*"
	Protocol string `yaml:"protocol"` // "https" | "http" | "tcp" | "udp"
}

// NetworkInbound is reserved for future use.
type NetworkInbound struct{}

// ProcessScope declares permitted tool spawns.
type ProcessScope struct {
	Permit []ProcessPermit `yaml:"permit,omitempty"`
}

// ProcessPermit names a single permitted tool.
type ProcessPermit struct {
	Tool string `yaml:"tool"`
}

// StateMutationScope declares a permitted higher-level state mutation.
type StateMutationScope struct {
	ResourceType       string `yaml:"resource_type"`
	ResourceIdentifier string `yaml:"resource_identifier,omitempty"`
	Operation          string `yaml:"operation,omitempty"`
}

// Budget declares resource limits for the cast.
// format/flight-plan/v0.1/FLIGHT_PLAN_FORMAT.md §budget
type Budget struct {
	// Duration is the maximum wall-clock time for the cast.
	// Parsed duration string: "10m", "1h30m", "PT5M", etc.
	Duration string `yaml:"duration,omitempty"`

	// Tokens is the maximum token spend, as integer count or currency string.
	Tokens string `yaml:"tokens,omitempty"`

	// Stoops is the maximum number of LKI intent invocations.
	Stoops int `yaml:"stoops,omitempty"`

	// Cost is an optional overall cost cap (currency string).
	Cost string `yaml:"cost,omitempty"`
}

// ParsedBudget holds the budget after unit parsing.
type ParsedBudget struct {
	DurationMS  int64 // parsed from Budget.Duration, in milliseconds
	TokensCount int64 // parsed from Budget.Tokens as count (or 0 if currency)
	TokensCents int64 // parsed from Budget.Tokens as cents (or 0 if count)
	Stoops      int   // from Budget.Stoops (default 100)
	CostCents   int64 // parsed from Budget.Cost (or 0 if not set)
}

// Recall declares conditions for terminating the cast.
// format/flight-plan/v0.1/FLIGHT_PLAN_FORMAT.md §recall
type Recall struct {
	SuccessCriteria []string `yaml:"success_criteria,omitempty"`
	AbortOn         AbortOn  `yaml:"abort_on"`
}

// AbortOn is the set of abort triggers.
type AbortOn struct {
	// ThwartedStoop is how to handle Cedar-denied actions.
	// Valid values: "any", "first", or a list of rules.
	// The YAML value may be a string or a list.
	ThwartedStoop ThwartedStoopSpec `yaml:"thwarted_stoop,omitempty"`

	BudgetExhausted *bool `yaml:"budget_exhausted,omitempty"`
	Timeout         *bool `yaml:"timeout,omitempty"`
	Explicit        *bool `yaml:"explicit,omitempty"`
}

// ThwartedStoopSpec holds either a string value ("any", "first") or a
// list of rules. YAML can supply either form.
type ThwartedStoopSpec struct {
	Value string       // "any" | "first" | "" (if rules is non-empty)
	Rules []ThwartRule // ordered rules; see ThwartRule
}

// Metadata is operator-supplied organizational data.
type Metadata struct {
	Ticket      string   `yaml:"ticket,omitempty"`
	Description string   `yaml:"description,omitempty"`
	Tags        []string `yaml:"tags,omitempty"`
}

// ─── Cast plan types ─────────────────────────────────────────────────────────

// CastPlan is the output of the compiler — the internal representation
// the gauntlet runtime eventually consumes.
// format/flight-plan/v0.1/FLIGHT_PLAN_FORMAT.md §compilation-contract
type CastPlan struct {
	CastPlanVersion string `yaml:"cast_plan_version" json:"cast_plan_version"`

	// Mode is "" for a cast, or PlanModeGuard for a guard plan (#56): an
	// always-on session with policy and audit but no quarry, runtime
	// limits or recall.
	Mode string `yaml:"mode,omitempty" json:"mode,omitempty"`

	Quarry   string `yaml:"quarry"   json:"quarry"`
	Bird     string `yaml:"bird"     json:"bird"`
	Falconer string `yaml:"falconer" json:"falconer"`

	CedarPolicies CedarPolicies `yaml:"cedar_policies" json:"cedar_policies"`
	Runtime       RuntimeSpec   `yaml:"runtime"        json:"runtime"`
	Recall        CastRecall    `yaml:"recall"         json:"recall"`

	SuccessCriteria []string     `yaml:"success_criteria,omitempty" json:"success_criteria,omitempty"`
	Metadata        *Metadata    `yaml:"metadata,omitempty"         json:"metadata,omitempty"`
	CompiledFrom    CompiledFrom `yaml:"compiled_from"            json:"compiled_from"`

	// Intent inclusion audit (added by compiler; not in draft format — see
	// findings/v0.2.md F-046 for the rationale)
	AllowedIntents []IntentRecord `yaml:"allowed_intents,omitempty" json:"allowed_intents,omitempty"`
	OmittedIntents []IntentRecord `yaml:"omitted_intents,omitempty" json:"omitted_intents,omitempty"`

	// Warnings are the validation warnings the plan compiled with (a
	// --strict compile fails on them instead). Not serialized: they
	// describe the compile, not the cast.
	Warnings []ValidationIssue `yaml:"-" json:"-"`
}

// PlanModeGuard marks a compiled guard plan.
const PlanModeGuard = "guard"

// IsGuard reports whether the plan is a guard plan.
func (p *CastPlan) IsGuard() bool { return p.Mode == PlanModeGuard }

// CedarPolicies holds all Cedar policy text for the cast.
type CedarPolicies struct {
	SafetyFloor    string            `yaml:"safety_floor"          json:"safety_floor"`
	Baselines      map[string]string `yaml:"baselines,omitempty"   json:"baselines,omitempty"`
	TenantTemplate string            `yaml:"tenant_template"       json:"tenant_template"`
}

// RuntimeSpec holds the runtime enforcement parameters.
type RuntimeSpec struct {
	TimeoutMS         int64  `yaml:"timeout_ms"          json:"timeout_ms"`
	StoopLimit        int    `yaml:"stoop_limit"         json:"stoop_limit"`
	CostLimitUnits    int64  `yaml:"cost_limit_units"    json:"cost_limit_units"`
	CostLimitResource string `yaml:"cost_limit_resource" json:"cost_limit_resource"`
}

// CastRecall holds the recall triggers in the cast plan.
type CastRecall struct {
	AbortOnThwartedStoop   interface{} `yaml:"abort_on_thwarted_stoop"   json:"abort_on_thwarted_stoop"`
	AbortOnBudgetExhausted bool        `yaml:"abort_on_budget_exhausted" json:"abort_on_budget_exhausted"`
	AbortOnTimeout         bool        `yaml:"abort_on_timeout"          json:"abort_on_timeout"`
	AbortOnExplicitRecall  bool        `yaml:"abort_on_explicit_recall"  json:"abort_on_explicit_recall"`
}

// CompiledFrom records the provenance of the cast plan.
type CompiledFrom struct {
	// FlightPlanVersion is the flight plan format the source was compiled
	// as (format/flight-plan/v<version>/).
	FlightPlanVersion string `yaml:"flight_plan_version" json:"flight_plan_version"`
	FlightPlanSHA256  string `yaml:"flight_plan_sha256" json:"flight_plan_sha256"`
	CompilerVersion   string `yaml:"compiler_version"   json:"compiler_version"`
	CompiledAt        string `yaml:"compiled_at"        json:"compiled_at"`
	// WorkspaceOverride is set when the compiler replaced scope.workspace
	// (flightplan-compile --workspace); the source hash doesn't cover it.
	WorkspaceOverride string `yaml:"workspace_override,omitempty" json:"workspace_override,omitempty"`
}

// IntentRecord is one entry in allowed_intents or omitted_intents.
type IntentRecord struct {
	Intent         string `yaml:"intent"                   json:"intent"`
	IntentVersion  string `yaml:"intent_version"           json:"intent_version"`
	ReasonIncluded string `yaml:"reason_included,omitempty" json:"reason_included,omitempty"`
	ReasonOmitted  string `yaml:"reason_omitted,omitempty"  json:"reason_omitted,omitempty"`
}

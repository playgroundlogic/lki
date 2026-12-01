package quill

// Entry is one audit log entry per LKI_FORMAT Chapter 10.
// Every intent invocation produces exactly one Entry, regardless of outcome.
// The EntryID is the SHA-256 of the entry's canonical JSON, excluding
// entry_id itself (see EntryID in canonical.go).
type Entry struct {
	// Identity and timing
	EntryID       string `json:"entry_id"`
	SchemaVersion string `json:"schema_version"` // "0.2"
	Timestamp     string `json:"timestamp"`      // RFC3339 with millisecond precision

	// Cast/stoop context (not in the Chapter 10 schema per se, but required for
	// the gauntlet's append-only quill log — F-048 notes this gap)
	CastID      string `json:"cast_id,omitempty"` // empty for guard sessions (#56)
	StoopNumber int    `json:"stoop_number"`

	// Schema 0.3 (design/v0.3-audit-schema.md). All optional, so schema
	// 0.2 entries hash exactly as before.
	SessionMode string         `json:"session_mode,omitempty"` // "cast" | "guard"
	Segment     *SegmentRecord `json:"segment,omitempty"`      // on the first entry of a continuing guard log
	PrevEntryID string         `json:"prev_entry_id,omitempty"`
	// DecisionEntryID links an "execution" entry to the decision entry
	// written before the command ran.
	DecisionEntryID string `json:"decision_entry_id,omitempty"`

	// Principal
	Principal PrincipalRecord `json:"principal"`

	// Intent identification
	Intent IntentRecord `json:"intent"`

	// Input
	IntentParameters map[string]any `json:"intent_parameters,omitempty"`
	ResourceBounds   map[string]any `json:"resource_bounds,omitempty"`

	// Observed environment state at request time (10.5)
	ObservedState map[string]map[string]any `json:"observed_state,omitempty"`

	// Capability resolution
	ResolvedCapabilities []ResolvedCapability `json:"resolved_capabilities,omitempty"`

	// PDP evaluation (10.4)
	PDPDecisions []PDPDecisionRecord `json:"pdp_decisions,omitempty"`

	// Atomic outcome
	IntentOutcome string `json:"intent_outcome"` // "Allow" | "Deny" | "Error"

	// Execution (10.6) — only when IntentOutcome is "Allow"
	Execution *ExecutionRecord `json:"execution,omitempty"`

	// EntryType distinguishes normal entries from correction entries (10.3)
	EntryType string `json:"entry_type,omitempty"` // "" | "correction" | "cast_summary" | "execution" (schema 0.3)

	// For cast_summary entries
	CastSummary *CastSummaryRecord `json:"cast_summary,omitempty"`
}

// PrincipalRecord records the principal for the stoop.
type PrincipalRecord struct {
	ID        string   `json:"id"`
	SessionID string   `json:"session_id"`
	Labels    []string `json:"labels"`
}

// IntentRecord identifies the intent invoked.
type IntentRecord struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// ResolvedCapability is one fully-expanded capability instance.
type ResolvedCapability struct {
	Source     string `json:"source"`      // e.g. "filesystem[0]", "network[0]"
	Purpose    string `json:"purpose"`     // "user_facing" | "implementation_detail"
	Details    string `json:"details"`     // human-readable summary
	ActionName string `json:"action_name"` // Cedar action name e.g. "Filesystem::Write"
	ResourceID string `json:"resource_id"` // entity ID being acted upon
}

// PDPDecisionRecord records one Cedar PDP evaluation per capability (10.4).
type PDPDecisionRecord struct {
	CapabilitySource     string       `json:"capability_source"` // e.g. "filesystem[0]"
	CedarRequest         CedarRequest `json:"cedar_request"`
	Decision             string       `json:"decision"` // "Allow" | "Deny"
	DeterminingPolicies  []string     `json:"determining_policies,omitempty"`
	DeterminingReason    string       `json:"determining_reason,omitempty"`
	EvaluationDurationMS int64        `json:"evaluation_duration_ms"`
}

// CedarRequest is the Cedar request shape logged for forensics.
type CedarRequest struct {
	Principal string         `json:"principal"`
	Action    string         `json:"action"`
	Resource  string         `json:"resource"`
	Context   map[string]any `json:"context,omitempty"`
}

// ExecutionRecord records the execution outcome (10.6).
// Present only when IntentOutcome is "Allow".
type ExecutionRecord struct {
	StartedAt   string `json:"started_at"`
	CompletedAt string `json:"completed_at"`
	DurationMS  int64  `json:"duration_ms"`
	Result      string `json:"result"` // "success" | "failure"
	// Failure details
	Error *ExecutionError `json:"error,omitempty"`
	// Compute resources actually consumed
	ActualCost map[string]any `json:"actual_cost,omitempty"`
}

// ExecutionError captures failure details per Chapter 10.6.
type ExecutionError struct {
	Type             string `json:"type"` // "tool_invocation_failure" | "constraint_violation" | "timeout" | "unexpected"
	Message          string `json:"message,omitempty"`
	ExitCode         int    `json:"exit_code,omitempty"`
	Stderr           string `json:"stderr,omitempty"`
	StructuredReason string `json:"structured_reason,omitempty"`
}

// CastSummaryRecord is emitted as the final quill entry for a cast.
type CastSummaryRecord struct {
	TotalStoops    int    `json:"total_stoops"`
	AllowedStoops  int    `json:"allowed_stoops"`
	ThwartedStoops int    `json:"thwarted_stoops"`
	RecallReason   string `json:"recall_reason"`
	DurationMS     int64  `json:"duration_ms"`
	// Usage is the LLM usage the agent reported, with the cast budget.
	Usage *UsageRecord `json:"usage,omitempty"`
	// EntryCount (schema 0.3) is the number of entries in the log,
	// including this summary, so truncation of the log is detectable.
	EntryCount int `json:"entry_count,omitempty"`
}

// SegmentRecord marks a log that continues an earlier one (a guard
// session segmented by ending and restarting the session).
type SegmentRecord struct {
	Index       int    `json:"index"`
	PreviousLog string `json:"previous_log,omitempty"`
}

// UsageRecord records reported LLM usage against the cast budget.
type UsageRecord struct {
	InputTokens              int64   `json:"input_tokens"`
	OutputTokens             int64   `json:"output_tokens"`
	CacheCreationInputTokens int64   `json:"cache_creation_input_tokens"`
	CacheReadInputTokens     int64   `json:"cache_read_input_tokens"`
	CostCents                float64 `json:"cost_cents"`
	BudgetLimit              int64   `json:"budget_limit"`    // in BudgetResource units; -1 unlimited
	BudgetResource           string  `json:"budget_resource"` // "tokens" | "cents"
	BudgetExhausted          bool    `json:"budget_exhausted"`
}

package cast

import (
	"time"

	"github.com/playgroundlogic/lki/internal/agent"
	"github.com/playgroundlogic/lki/internal/flightplan"
	"github.com/playgroundlogic/lki/internal/intentstub"
	"github.com/playgroundlogic/lki/internal/pdp"
	"github.com/playgroundlogic/lki/internal/quill"
	"github.com/playgroundlogic/lki/internal/semantics"
	"github.com/playgroundlogic/lki/internal/spec"
	"github.com/playgroundlogic/lki/internal/types"
)

// RecallReason explains why a cast terminated.
type RecallReason string

const (
	RecallAgentComplete   RecallReason = "agent_complete"
	RecallThwartedStoop   RecallReason = "thwarted_stoop"
	RecallStoopLimit      RecallReason = "stoop_limit"
	RecallTimeout         RecallReason = "timeout"
	RecallBudgetExhausted RecallReason = "budget_exhausted"
	// RecallModelRefusal: the model declined to continue (stop_reason
	// "refusal"); the agent ends the cast.
	RecallModelRefusal RecallReason = "model_refusal"
	// RecallAgentError: the agent failed, for example on a model API error.
	// The cast summary is still written.
	RecallAgentError RecallReason = "agent_error"
	RecallExplicit   RecallReason = "explicit"
)

// Config configures a cast run.
type Config struct {
	// CastID is the short hex identifier for the cast.
	// If empty, a random 8-char hex ID is generated.
	CastID string

	// SpecsDir is the path to the LKI specs directory (specs/cli/).
	// Used to load intent specs for PDP query construction.
	SpecsDir string

	// QuillDir is the directory for quill log files.
	// Default: ".lki/quills"
	QuillDir string

	// Executor handles authorized intent execution. The CLI supplies a resolver.
	// If unset, embedded callers receive the stub executor.
	Executor intentstub.IntentExecutor

	// Now returns the current time. Injectable for testing.
	Now func() time.Time

	// Verbose: if true, print quill summary lines to stdout.
	Verbose bool

	// Model is the LLM model the agent actually runs, when known. It is
	// recorded as a "model:<id>" principal label next to the plan's
	// declared "bird:<id>", so the audit trail shows both. Empty for
	// scripted agents.
	Model string

	// PreviousLog names the quill log this session continues (a guard
	// session segmented by ending and restarting). Its last entry starts
	// this log's chain. Format 0.3 sessions only.
	PreviousLog string
}

// Usage is LLM consumption for one or more model turns, reported by the
// agent (the cast sees stoops, not model calls).
type Usage struct {
	InputTokens              int64
	OutputTokens             int64
	CacheCreationInputTokens int64
	CacheReadInputTokens     int64
	// CostCents is the cost in US cents at the bird's pricing, computed by
	// the reporter. Required when the plan's budget is denominated in cents.
	CostCents float64
}

// Tokens is the total token count across all categories.
func (u Usage) Tokens() int64 {
	return u.InputTokens + u.OutputTokens + u.CacheCreationInputTokens + u.CacheReadInputTokens
}

// Cast is one running or completed cast instance.
type Cast struct {
	cfg      Config
	plan     *flightplan.CastPlan
	schema   *pdp.Schema
	policies *pdp.Policies
	specs    map[string]*spec.Spec // keyed by intent name; the versions the plan pins
	// formatVersion is the LKI format of specs (one per session).
	formatVersion string
	// segment is put on the first entry of a log that continues another.
	segment *quill.SegmentRecord
	// Format 0.3+ sessions: the registries and each pinned spec compiled
	// with internal/grammar (nil for format 0.2).
	registry *types.Registry
	compiled map[string]*semantics.Spec

	id        string
	startTime time.Time

	stoopCounter   int
	allowedStoops  int
	thwartedStoops int

	usage           Usage // accumulated reported usage
	budgetExhausted bool
	recallReason    RecallReason

	quillWriter *quill.Writer
}

// StoopRecord is the per-stoop execution record assembled during the cast loop.
type StoopRecord struct {
	Number      int
	Action      agent.Action
	PDPQueries  []PDPQuery
	Allowed     bool
	Result      any
	StartedAt   time.Time
	CompletedAt time.Time
}

// PDPQuery is one Cedar authorization query constructed for a stoop.
type PDPQuery struct {
	CapabilitySource string
	Query            pdp.Query
	Decision         pdp.Decision
	DurationMS       int64
}

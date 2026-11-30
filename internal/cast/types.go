package cast

import (
	"time"

	"github.com/playgroundlogic/lki/internal/agent"
	"github.com/playgroundlogic/lki/internal/flightplan"
	"github.com/playgroundlogic/lki/internal/intentstub"
	"github.com/playgroundlogic/lki/internal/pdp"
	"github.com/playgroundlogic/lki/internal/quill"
	"github.com/playgroundlogic/lki/internal/spec"
)

// RecallReason explains why a cast terminated.
type RecallReason string

const (
	RecallAgentComplete   RecallReason = "agent_complete"
	RecallThwartedStoop   RecallReason = "thwarted_stoop"
	RecallStoopLimit      RecallReason = "stoop_limit"
	RecallTimeout         RecallReason = "timeout"
	RecallBudgetExhausted RecallReason = "budget_exhausted"
	RecallExplicit        RecallReason = "explicit"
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

	// Executor handles (stubbed) intent execution.
	// Default: intentstub.StubExecutor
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
}

// Cast is one running or completed cast instance.
type Cast struct {
	cfg      Config
	plan     *flightplan.CastPlan
	schema   *pdp.Schema
	policies *pdp.Policies
	specs    map[string]*spec.Spec // keyed by intent name

	id        string
	startTime time.Time

	stoopCounter   int
	allowedStoops  int
	thwartedStoops int
	recallReason   RecallReason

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

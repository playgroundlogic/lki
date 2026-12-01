package gauntlet

import (
	"fmt"
	"time"

	"github.com/playgroundlogic/lki/internal/cast"
	"github.com/playgroundlogic/lki/internal/toolspec"
)

// ── Public types ─────────────────────────────────────────────────────────────

// SessionConfig carries the parameters for StartSession. The plan decides
// the mode: a cast plan starts a cast, a guard plan a guard session.
type SessionConfig struct {
	// Plan is the compiled plan (LoadPlan, ParsePlan). Required. A guard
	// plan (flightplan-compile --guard) starts a guard-mode session: every
	// stoop is policy-checked and quilled, and the session is never
	// recalled (no stoop limit, timeout, budget or recall).
	Plan *Plan

	// SpecsDir is the path to the LKI specs directory (specs/cli/).
	// Defaults to ./specs/cli relative to the working directory.
	SpecsDir string

	// QuillDir is the directory for quill log files.
	// Defaults to .lki/quills
	QuillDir string

	// CastID overrides the random cast ID (useful for tests and demos).
	CastID string

	// Executor runs authorized intents. Use NewResolverExecutor for real
	// execution. If unset, the session uses the stub executor (no side
	// effects).
	Executor Executor

	// Now overrides the time source (injectable for tests).
	Now func() time.Time

	// Verbose: if true, print quill summary lines to stdout per stoop.
	Verbose bool

	// Model is the LLM model the framework's agent runs. It is recorded in
	// every quill entry as a "model:<id>" principal label, next to the
	// plan's "bird:<id>". Leave empty if the agent is not an LLM.
	Model string

	// PreviousLog is the quill log this session continues, for a guard
	// session segmented by ending and restarting it. The new log's chain
	// starts from that log's last entry. Format 0.3 sessions only.
	PreviousLog string
}

// Session is a live LKI session. Obtain from StartSession; use with Stoop.
// Sessions are not safe for concurrent use.
type Session struct {
	c    *cast.Cast
	done bool
}

// ToolDefinition is a provider-neutral tool definition for framework adapters.
// Adapters translate this into their native tool format.
type ToolDefinition struct {
	// Name is the LKI intent name.
	Name string
	// Description is the composed description from the intent spec.
	Description string
	// InputSchema is the JSON Schema (draft-07) for the tool's input parameters.
	// It is a map[string]any matching the JSON Schema object shape.
	InputSchema map[string]any
}

// Decision is the PDP outcome for a stoop.
type Decision int

const (
	Allowed  Decision = iota
	Thwarted          // Cedar denied the action
	// Rejected: the request was refused for its inputs before any policy
	// decision; RejectReason says how to correct it. Not a thwart.
	Rejected
)

func (d Decision) String() string {
	switch d {
	case Allowed:
		return "Allowed"
	case Rejected:
		return "Rejected"
	}
	return "Thwarted"
}

// SessionStatus describes the cast's lifecycle state after a stoop.
type SessionStatus int

const (
	Running  SessionStatus = iota
	Recalled               // a recall condition was triggered
)

// RecallReason explains why a cast was recalled.
type RecallReason = cast.RecallReason

const (
	RecallAgentComplete   = cast.RecallAgentComplete
	RecallThwartedStoop   = cast.RecallThwartedStoop
	RecallStoopLimit      = cast.RecallStoopLimit
	RecallTimeout         = cast.RecallTimeout
	RecallBudgetExhausted = cast.RecallBudgetExhausted
	RecallModelRefusal    = cast.RecallModelRefusal
	RecallAgentError      = cast.RecallAgentError
	RecallExplicit        = cast.RecallExplicit
	// RecallInterrupted: the host process was interrupted on a plan that
	// doesn't accept explicit recall (abort_on.explicit: false).
	RecallInterrupted = cast.RecallInterrupted
	// RecallSessionEnded: a guard session ended. Guard sessions are never
	// recalled; this is the reason EndSession records by default.
	RecallSessionEnded = cast.RecallSessionEnded
)

// StoopOutcome is the result of one Stoop call.
type StoopOutcome struct {
	// Decision is Allowed or Thwarted.
	Decision Decision

	// Result is the (possibly stubbed) intent result, when Decision == Allowed.
	Result any

	// ExecutionError is non-empty when Decision == Allowed but the intent
	// failed to execute. Agents should report it to the model as a failed
	// tool call, not as a result.
	ExecutionError string

	// RejectReason explains a Rejected request and how to correct it.
	RejectReason string

	// ThwartReason is a human-readable explanation, when Decision == Thwarted.
	ThwartReason string

	// ThwartPolicies lists the Cedar policy IDs that caused the denial.
	ThwartPolicies []string

	// SessionStatus indicates whether the cast is still Running or has been Recalled.
	SessionStatus SessionStatus

	// RecallReason is set when SessionStatus == Recalled.
	RecallReason RecallReason
}

// SessionSummary is returned by EndSession.
type SessionSummary struct {
	CastID         string
	TotalStoops    int
	AllowedStoops  int
	ThwartedStoops int
	RecallReason   RecallReason
	DurationMS     int64
	QuillPath      string
	// Usage is the total LLM usage reported with ReportUsage.
	Usage Usage
}

// Usage is the LLM usage of one model turn, reported with ReportUsage.
type Usage struct {
	InputTokens              int64
	OutputTokens             int64
	CacheCreationInputTokens int64
	CacheReadInputTokens     int64
	// CostCents is the turn's cost in US cents at the bird's pricing.
	// Required when the plan's token budget is a currency amount.
	CostCents float64
}

// ── Surface A ─────────────────────────────────────────────────────────────────

// StartSession initializes a new LKI session from a cast plan.
// It loads Cedar policies from the plan, loads specs, opens the quill log,
// zeroes the stoop counter, and starts the timeout clock.
func StartSession(cfg SessionConfig) (*Session, error) {
	if cfg.Plan == nil || cfg.Plan.p == nil {
		return nil, fmt.Errorf("StartSession: Plan is required")
	}

	c, err := cast.NewCast(cfg.Plan.p, cast.Config{
		CastID:      cfg.CastID,
		SpecsDir:    cfg.SpecsDir,
		QuillDir:    cfg.QuillDir,
		Executor:    internalExecutor(cfg.Executor),
		Now:         cfg.Now,
		Verbose:     cfg.Verbose,
		Model:       cfg.Model,
		PreviousLog: cfg.PreviousLog,
	})
	if err != nil {
		return nil, fmt.Errorf("StartSession: %w", err)
	}

	// Set start time (Run would set this; Surface A sets it explicitly)
	now := time.Now()
	if cfg.Now != nil {
		now = cfg.Now()
	}
	c.SetStartTime(now)

	return &Session{c: c}, nil
}

// ToolManifest returns the LKI intents available in this session as
// provider-neutral tool definitions. Framework adapters translate these
// into their native tool format.
func ToolManifest(s *Session) []ToolDefinition {
	defs := s.c.ToolDefs()
	result := make([]ToolDefinition, 0, len(defs))
	for _, d := range defs {
		// Build input schema as map[string]any from toolspec.Schema
		schema := schemaToMap(d.InputSchema)
		result = append(result, ToolDefinition{
			Name:        d.Name,
			Description: d.Description,
			InputSchema: schema,
		})
	}
	return result
}

// Stoop submits one tool invocation. LKI evaluates policy (PDP), executes
// the intent if permitted, emits a quill, and checks recall conditions.
// Returns the outcome; never returns an error for policy denials (those
// are Thwarted outcomes).
func Stoop(s *Session, intentName string, params map[string]any) (StoopOutcome, error) {
	if s.done {
		return StoopOutcome{}, fmt.Errorf("Stoop: session is already ended")
	}

	// A falconer's `gauntlet recall` stops the cast before this stoop.
	if recall := s.c.CheckExplicitRecall(); recall != "" {
		return StoopOutcome{
			Decision:      Thwarted,
			ThwartReason:  "cast recalled by the falconer",
			SessionStatus: Recalled,
			RecallReason:  recall,
		}, nil
	}

	// A cast whose budget is exhausted takes no further stoops.
	if recall := s.c.CheckBudgetRecall(); recall != "" {
		return StoopOutcome{
			Decision:      Thwarted,
			ThwartReason:  "cast budget exhausted",
			SessionStatus: Recalled,
			RecallReason:  recall,
		}, nil
	}

	// Check timeout before processing
	if recall := s.c.CheckTimeoutRecall(); recall != "" {
		return StoopOutcome{
			Decision:      Thwarted,
			ThwartReason:  "cast timeout reached",
			SessionStatus: Recalled,
			RecallReason:  recall,
		}, nil
	}

	result, recall, err := s.c.ExecuteStoop(intentName, params)
	if err != nil {
		return StoopOutcome{}, fmt.Errorf("Stoop(%s): %w", intentName, err)
	}

	outcome := StoopOutcome{}
	if result.Rejected {
		outcome.Decision = Rejected
		outcome.RejectReason = result.RejectReason
	} else if result.Allowed {
		outcome.Decision = Allowed
		outcome.Result = result.Result
		if result.ExecError != nil {
			outcome.ExecutionError = result.ExecError.Error()
		}
	} else {
		outcome.Decision = Thwarted
		outcome.ThwartReason = result.ThwartReason
		outcome.ThwartPolicies = result.ThwartPolicies
	}

	if recall != "" {
		outcome.SessionStatus = Recalled
		outcome.RecallReason = recall
	} else {
		outcome.SessionStatus = Running
	}

	return outcome, nil
}

// ReportUsage records the LLM usage of one model turn against the cast
// budget. Agents call it after every model response, including the last,
// because the gauntlet sees stoops, not model calls. When the budget is
// exhausted and the plan recalls on exhaustion, it returns
// RecallBudgetExhausted: the agent stops and calls EndSession with it, and
// further Stoop calls are thwarted. A budget given as a currency amount
// needs CostCents on every report.
func ReportUsage(s *Session, u Usage) (RecallReason, error) {
	if s.done {
		return "", fmt.Errorf("ReportUsage: session is already ended")
	}
	return s.c.ReportUsage(cast.Usage{
		InputTokens:              u.InputTokens,
		OutputTokens:             u.OutputTokens,
		CacheCreationInputTokens: u.CacheCreationInputTokens,
		CacheReadInputTokens:     u.CacheReadInputTokens,
		CostCents:                u.CostCents,
	})
}

// EndSession terminates the session explicitly. It emits the cast-summary
// quill, finalizes the quill log, and returns a summary.
// Call this whether the cast ended normally or was recalled.
func EndSession(s *Session, reason RecallReason) (SessionSummary, error) {
	if s.done {
		return SessionSummary{}, fmt.Errorf("EndSession: already called")
	}
	s.done = true

	if reason == "" {
		reason = RecallAgentComplete
		if s.c.IsGuard() {
			reason = RecallSessionEnded
		}
	}
	s.c.FinalizeQuill(reason)

	plan := s.c.Plan()
	var durationMS int64
	if !s.c.StartTime().IsZero() {
		durationMS = time.Since(s.c.StartTime()).Milliseconds()
	}

	_ = plan
	return SessionSummary{
		CastID:         s.c.ID(),
		TotalStoops:    s.c.StoopCounter(),
		AllowedStoops:  s.c.AllowedStoops(),
		ThwartedStoops: s.c.ThwartedStoops(),
		RecallReason:   reason,
		DurationMS:     durationMS,
		QuillPath:      s.c.QuillPath(),
		Usage: func(u cast.Usage) Usage {
			return Usage{u.InputTokens, u.OutputTokens, u.CacheCreationInputTokens, u.CacheReadInputTokens, u.CostCents}
		}(s.c.Usage()),
	}, nil
}

// InterruptReason is the reason to pass to EndSession when the host
// process is interrupted (SIGINT, SIGTERM, or the framework's own cancel):
// RecallExplicit, or RecallInterrupted when the plan sets
// abort_on.explicit: false.
func (s *Session) InterruptReason() RecallReason { return s.c.InterruptReason() }

// IsGuard reports whether this is a guard-mode session.
func (s *Session) IsGuard() bool { return s.c.IsGuard() }

// CastID returns the session's cast ID (for a guard session, its session
// ID; guard quill entries carry it as principal.session_id).
func (s *Session) CastID() string { return s.c.ID() }

// QuillPath returns the path of the session's quill log.
func (s *Session) QuillPath() string { return s.c.QuillPath() }

// ── Helpers ──────────────────────────────────────────────────────────────────

// schemaToMap converts a toolspec.Schema to the map[string]any shape
// suitable for JSON Schema consumers.
func schemaToMap(schema toolspec.Schema) map[string]any {
	m := map[string]any{
		"type": schema.Type,
	}
	if len(schema.Properties) > 0 {
		props := make(map[string]any, len(schema.Properties))
		for k, v := range schema.Properties {
			props[k] = propertyToMap(v)
		}
		m["properties"] = props
	}
	if len(schema.Required) > 0 {
		m["required"] = schema.Required
	}
	return m
}

func propertyToMap(p toolspec.Property) map[string]any {
	m := make(map[string]any)
	if p.Type != "" {
		m["type"] = p.Type
	}
	if p.Format != "" {
		m["format"] = p.Format
	}
	if p.Description != "" {
		m["description"] = p.Description
	}
	if p.Pattern != "" {
		m["pattern"] = p.Pattern
	}
	if len(p.Enum) > 0 {
		m["enum"] = p.Enum
	}
	if p.Default != nil {
		m["default"] = p.Default
	}
	if p.Items != nil {
		m["items"] = propertyToMap(*p.Items)
	}
	if p.AdditionalProperties != nil {
		m["additionalProperties"] = propertyToMap(*p.AdditionalProperties)
	}
	return m
}

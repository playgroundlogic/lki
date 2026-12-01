package cast

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/playgroundlogic/lki/internal/agent"
	"github.com/playgroundlogic/lki/internal/flightplan"
	"github.com/playgroundlogic/lki/internal/intentstub"
	"github.com/playgroundlogic/lki/internal/pdp"
	"github.com/playgroundlogic/lki/internal/quill"
	"github.com/playgroundlogic/lki/internal/resolver"
	"github.com/playgroundlogic/lki/internal/semantics"
	"github.com/playgroundlogic/lki/internal/spec"
	"github.com/playgroundlogic/lki/internal/toolspec"
	"github.com/playgroundlogic/lki/internal/types"
)

// StoopResult is the outcome of one stoop. Returned by ExecuteStoop.
// Used by both the Model-1 host-drives path and the Surface A interceptor path.
type StoopResult struct {
	Allowed        bool
	Result         any      // intent result when Allowed
	ThwartReason   string   // when !Allowed
	ThwartPolicies []string // Cedar policy IDs when !Allowed
	// ExecError is set when the stoop was Allowed but the intent failed to
	// execute (for example, the tool exited non-zero).
	ExecError error
	// Rejected is set when the request was refused for its inputs before
	// any policy decision (see RequestError); RejectReason says why.
	Rejected     bool
	RejectReason string
	QuillEntry   *quill.Entry
}

// NewCast initializes a Cast from a cast plan.
func NewCast(plan *flightplan.CastPlan, cfg Config) (*Cast, error) {
	// Resolve defaults
	if cfg.CastID == "" {
		cfg.CastID = randomCastID()
		if plan.IsGuard() {
			cfg.CastID = "guard-" + cfg.CastID
		}
	}
	if cfg.QuillDir == "" {
		cfg.QuillDir = ".lki/quills"
	}
	if cfg.Executor == nil {
		cfg.Executor = &intentstub.StubExecutor{}
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.SpecsDir == "" {
		cwd, _ := os.Getwd()
		cfg.SpecsDir = filepath.Join(cwd, "specs", "cli")
	}

	c := &Cast{
		cfg:  cfg,
		plan: plan,
		id:   cfg.CastID,
	}

	// Load Cedar policies from the cast plan
	policiesText := buildPoliciesText(plan)
	policies, err := pdp.LoadPolicies(policiesText)
	if err != nil {
		return nil, fmt.Errorf("NewCast: load policies: %w", err)
	}
	c.policies = policies

	schemaText := ""
	if plan.CedarPolicies.SafetyFloor != "" {
		schemaText = "// schema for cast " + cfg.CastID
	}
	schema, err := pdp.LoadSchema(schemaText)
	if err != nil {
		return nil, fmt.Errorf("NewCast: load schema: %w", err)
	}
	c.schema = schema

	// Load the LKI specs the plan pins, for PDP query construction.
	specs, format, err := PlanSpecs(plan, cfg.SpecsDir)
	if err != nil {
		return nil, fmt.Errorf("NewCast: %w", err)
	}
	c.specs = specs
	c.formatVersion = format
	if format != flightplan.DefaultLKIVersion {
		// Format 0.3+: load the registries and compile every pinned spec's
		// expressions and templates now, so spec errors stop the session
		// before any stoop.
		reg, err := types.Load(types.Locate(cfg.SpecsDir), format)
		if err != nil {
			return nil, fmt.Errorf("NewCast: %w", err)
		}
		c.registry = reg
		c.compiled = map[string]*semantics.Spec{}
		for intent, s := range specs {
			cs, err := semantics.For(s, reg)
			if err != nil {
				return nil, fmt.Errorf("NewCast: %w", err)
			}
			c.compiled[intent] = cs
		}
	}

	// Open quill log
	quillPath := filepath.Join(cfg.QuillDir, cfg.CastID+".jsonl")
	var qw *quill.Writer
	if c.chained() {
		qw, err = quill.NewChainWriter(quillPath)
	} else {
		qw, err = quill.NewWriter(quillPath)
	}
	if err != nil {
		return nil, fmt.Errorf("NewCast: open quill log: %w", err)
	}
	c.quillWriter = qw
	if cfg.PreviousLog != "" {
		if !c.chained() {
			return nil, fmt.Errorf("NewCast: PreviousLog needs a format 0.3 session (audit schema 0.3)")
		}
		index, last, err := quill.PreviousSegment(cfg.PreviousLog)
		if err != nil {
			return nil, fmt.Errorf("NewCast: previous log %s: %w", cfg.PreviousLog, err)
		}
		qw.SetPrevious(last)
		c.segment = &quill.SegmentRecord{Index: index + 1, PreviousLog: quill.SegmentName(cfg.PreviousLog)}
	}
	c.clearRecall()

	return c, nil
}

// buildPoliciesText merges the cast plan's Cedar policies into one text block.
func buildPoliciesText(plan *flightplan.CastPlan) string {
	var parts []string
	if plan.CedarPolicies.SafetyFloor != "" {
		parts = append(parts, "// Safety floor\n"+plan.CedarPolicies.SafetyFloor)
	}
	for _, allowed := range plan.AllowedIntents {
		if baseline, ok := plan.CedarPolicies.Baselines[allowed.Intent]; ok && baseline != "" {
			parts = append(parts, fmt.Sprintf("// Baseline: %s\n%s", allowed.Intent, baseline))
		}
	}
	if plan.CedarPolicies.TenantTemplate != "" {
		parts = append(parts, "// Tenant template\n"+plan.CedarPolicies.TenantTemplate)
	}
	// Apply the same restriction to plans compiled by older releases.
	if !strings.Contains(plan.CedarPolicies.TenantTemplate, flightplan.GitInternalsPolicy) {
		parts = append(parts, flightplan.GitInternalsPolicy)
	}
	return strings.Join(parts, "\n\n")
}

// ExecuteStoop is the shared stoop body used by both the Model-1 host-drives
// path and the Surface A interceptor path.
//
// It increments the stoop counter, builds and evaluates PDP queries, executes
// the intent if permitted, emits a quill, and checks recall.
// It does NOT call agent.Observe — that is the caller's responsibility.
//
// Corresponds to Chapter 11's resolver pipeline (F-006 atomicity enforced).
func (c *Cast) ExecuteStoop(toolName string, params map[string]any) (StoopResult, RecallReason, error) {
	c.stoopCounter++
	start := c.cfg.Now()

	intentSpec, ok := c.specs[toolName]
	if !ok {
		thwartReason := "unknown intent: " + toolName
		e := c.buildThwartEntry(c.stoopCounter, toolName, params, nil, thwartReason, start)
		if err := c.emitQuill(e); err != nil && c.chained() {
			return StoopResult{}, "", err
		}
		if c.cfg.Verbose {
			fmt.Println(quill.SummaryLine(e))
		}
		return StoopResult{
			Allowed:      false,
			ThwartReason: thwartReason,
			QuillEntry:   e,
		}, c.checkThwartRecall(nil), nil
	}

	if failures := resolver.CheckRawPathConstraints(intentSpec, params); len(failures) != 0 {
		validation := resolver.ValidationResult{Errors: failures}
		r, err := c.rejectRequest(toolName, params, validation.Error(), start)
		return r, "", err
	}

	// Canonicalize FilePath parameters ONCE, before both policy evaluation and
	// execution. This closes F-053 (FilePath portion): Cedar evaluates the same
	// canonical path that the resolver executes against.
	params = CanonicalizeFilePaths(intentSpec, params, c.castWorkingDir())
	if err := spec.NormalizeNetworkValues(intentSpec, params); err != nil {
		return StoopResult{}, "", fmt.Errorf("invalid parameters for %s: %w", toolName, err)
	}

	principal := c.castPrincipal()
	var fields fieldEvaluator = v02Fields{params}
	if cs := c.compiled[toolName]; cs != nil {
		fields = &v03Fields{spec: cs, input: params}
	}
	queries, err := buildPDPQueriesWith(intentSpec, params, principal, c.id, fields)
	if err != nil {
		var rej *RequestError
		if errors.As(err, &rej) {
			r, err := c.rejectRequest(toolName, params, rej.Reason, start)
			return r, "", err
		}
		return StoopResult{}, "", fmt.Errorf("buildPDPQueries(%s): %w", toolName, err)
	}

	evaluated, allAllow, err := EvaluateStoop(c, queries)
	if err != nil {
		return StoopResult{}, "", fmt.Errorf("EvaluateStoop(%s): %w", toolName, err)
	}

	if !allAllow {
		c.thwartedStoops++
		e := c.buildThwartEntry(c.stoopCounter, toolName, params, evaluated, "", start)
		if err := c.emitQuill(e); err != nil && c.chained() {
			return StoopResult{}, "", err
		}

		thwartReason := "Cedar Deny"
		var thwartPolicies []string
		for _, q := range evaluated {
			if !q.Decision.Allowed {
				if len(q.Decision.DeterminingPolicies) > 0 {
					thwartReason = "policy: " + strings.Join(q.Decision.DeterminingPolicies, ",")
					thwartPolicies = q.Decision.DeterminingPolicies
				}
				break
			}
		}

		if c.cfg.Verbose {
			fmt.Println(quill.SummaryLine(e))
		}

		return StoopResult{
			Allowed:        false,
			ThwartReason:   thwartReason,
			ThwartPolicies: thwartPolicies,
			QuillEntry:     e,
		}, c.checkThwartRecall(evaluated), nil
	}

	c.allowedStoops++
	var decision *quill.Entry
	if c.chained() {
		// Schema 0.3: record the decision before anything runs; if it
		// can't be written, the command doesn't run.
		decision = c.buildDecisionEntry(c.stoopCounter, toolName, params, evaluated)
		decision.ObservedState = observedState(evaluated)
		if err := c.emitQuill(decision); err != nil {
			return StoopResult{}, "", fmt.Errorf("audit write failed; stoop not executed: %w", err)
		}
	}
	execResult := c.cfg.Executor.Execute(toolName, params)
	end := c.cfg.Now()

	var e *quill.Entry
	if c.chained() {
		e = c.baseEntry(c.stoopCounter, toolName, params)
		e.EntryType = "execution"
		e.IntentOutcome = "Allow"
		e.DecisionEntryID = decision.EntryID
		e.Execution = executionRecord(execResult, start, end)
		if err := c.emitQuill(e); err != nil {
			return StoopResult{}, "", fmt.Errorf("audit write failed after execution: %w", err)
		}
	} else {
		e = c.buildAllowEntry(c.stoopCounter, toolName, params, evaluated, execResult, start, end)
		e.ObservedState = observedState(evaluated)
		c.emitQuill(e)
	}

	if c.cfg.Verbose {
		fmt.Println(quill.SummaryLine(e))
	}

	var recall RecallReason
	if !c.guard() && c.plan.Runtime.StoopLimit > 0 && c.stoopCounter >= c.plan.Runtime.StoopLimit {
		recall = RecallStoopLimit
	}

	return StoopResult{
		Allowed:    true,
		Result:     execResult.Output,
		ExecError:  execResult.Error,
		QuillEntry: e,
	}, recall, nil
}

func (c *Cast) rejectRequest(toolName string, params map[string]any, reason string, start time.Time) (StoopResult, error) {
	e := c.buildRejectEntry(c.stoopCounter, toolName, params, reason, start)
	if err := c.emitQuill(e); err != nil && c.chained() {
		return StoopResult{}, err
	}
	if c.cfg.Verbose {
		fmt.Println(quill.SummaryLine(e))
	}
	return StoopResult{Rejected: true, RejectReason: reason, QuillEntry: e}, nil
}

// ReportUsage adds one model turn's usage to the cast total and checks it
// against the plan's budget (Runtime.CostLimitUnits in
// Runtime.CostLimitResource units: "tokens" or "cents"; <= 0 means
// unlimited). When the total reaches the limit, the budget is exhausted;
// if the plan recalls on budget exhaustion, RecallBudgetExhausted is
// returned. A cents budget requires the reporter to price its usage.
func (c *Cast) ReportUsage(u Usage) (RecallReason, error) {
	if u.InputTokens < 0 || u.OutputTokens < 0 || u.CacheCreationInputTokens < 0 ||
		u.CacheReadInputTokens < 0 || u.CostCents < 0 {
		return "", fmt.Errorf("ReportUsage: negative usage %+v", u)
	}
	limit, resource := c.plan.Runtime.CostLimitUnits, c.plan.Runtime.CostLimitResource
	if resource == "cents" && limit > 0 && u.Tokens() > 0 && u.CostCents == 0 {
		return "", fmt.Errorf("ReportUsage: the budget is %d cents but usage was reported without CostCents; price it at the bird's rates", limit)
	}
	c.usage.InputTokens += u.InputTokens
	c.usage.OutputTokens += u.OutputTokens
	c.usage.CacheCreationInputTokens += u.CacheCreationInputTokens
	c.usage.CacheReadInputTokens += u.CacheReadInputTokens
	c.usage.CostCents += u.CostCents

	if limit <= 0 {
		return "", nil
	}
	var spent float64
	switch resource {
	case "tokens":
		spent = float64(c.usage.Tokens())
	case "cents":
		spent = c.usage.CostCents
	default:
		return "", fmt.Errorf("ReportUsage: unknown budget resource %q", resource)
	}
	if spent >= float64(limit) {
		c.budgetExhausted = true
	}
	return c.CheckBudgetRecall(), nil
}

// CheckBudgetRecall returns RecallBudgetExhausted once the budget is
// exhausted and the plan recalls on exhaustion; otherwise "".
func (c *Cast) CheckBudgetRecall() RecallReason {
	if !c.guard() && c.budgetExhausted && c.plan.Recall.AbortOnBudgetExhausted {
		return RecallBudgetExhausted
	}
	return ""
}

// Usage returns the usage reported so far.
func (c *Cast) Usage() Usage { return c.usage }

// Run executes the cast loop until recall (Model 1 host-drives path).
// ag is the agent driving the cast. Cancelling ctx (an interrupt of the
// host process) recalls the cast with InterruptReason; a `gauntlet recall`
// control file recalls it with RecallExplicit before the next stoop.
// This calls ExecuteStoop for each stoop, then calls ag.Observe.
func (c *Cast) Run(ctx context.Context, ag agent.Agent) (RecallReason, error) {
	if c.guard() {
		return "", fmt.Errorf("Run: a guard plan has no quarry to run; drive a guard session through Surface A (gauntlet.Stoop)")
	}
	c.startTime = c.cfg.Now()

	tools, err := c.buildToolDefs()
	if err != nil {
		return "", fmt.Errorf("Run: build tool defs: %w", err)
	}

	if err := ag.Brief(c.plan.Quarry, tools); err != nil {
		return "", fmt.Errorf("Run: brief agent: %w", err)
	}

	if c.cfg.Verbose {
		fmt.Printf("cast/%s started  quarry: %s\n", c.id, firstLine(c.plan.Quarry))
	}

	var recall RecallReason

	for {
		select {
		case <-ctx.Done():
			recall = c.InterruptReason()
			goto done
		default:
		}
		if r := c.CheckExplicitRecall(); r != "" {
			recall = r
			goto done
		}

		if c.plan.Runtime.TimeoutMS > 0 {
			elapsed := c.cfg.Now().Sub(c.startTime).Milliseconds()
			if elapsed >= c.plan.Runtime.TimeoutMS {
				recall = RecallTimeout
				goto done
			}
		}

		action, err := ag.NextAction(ctx)
		if err != nil {
			if ctx.Err() != nil {
				// Interrupted while the agent was thinking.
				recall = c.InterruptReason()
				goto done
			}
			return "", fmt.Errorf("Run: NextAction: %w", err)
		}

		if action.Done {
			recall = RecallAgentComplete
			goto done
		}

		// Shared stoop body
		result, reason, err := c.ExecuteStoop(action.ToolName, action.Input)
		if err != nil {
			return "", fmt.Errorf("Run: stoop %d: %w", c.stoopCounter, err)
		}

		// Model-1: deliver result back to agent
		if result.Allowed {
			ag.Observe(agent.ActionResult{Result: result.Result})
		} else {
			ag.Observe(agent.ActionResult{
				Thwarted:     true,
				ThwartReason: result.ThwartReason,
			})
		}

		if reason != "" {
			recall = reason
			goto done
		}
	}

done:
	c.emitCastSummary(recall)
	if c.cfg.Verbose {
		fmt.Printf("cast/%s recall  %s\n", c.id, recall)
	}
	c.quillWriter.Close()
	c.clearRecall()
	return recall, nil
}

// StartTime returns the cast's start time (zero if not yet started).
func (c *Cast) StartTime() time.Time { return c.startTime }

// SetStartTime sets the cast start time (used by Surface A when not using Run).
func (c *Cast) SetStartTime(t time.Time) { c.startTime = t }

// CheckTimeoutRecall checks whether the cast has exceeded its timeout.
func (c *Cast) CheckTimeoutRecall() RecallReason {
	if !c.guard() && c.plan.Runtime.TimeoutMS > 0 && c.startTime != (time.Time{}) {
		elapsed := c.cfg.Now().Sub(c.startTime).Milliseconds()
		if elapsed >= c.plan.Runtime.TimeoutMS {
			return RecallTimeout
		}
	}
	return ""
}

// FinalizeQuill emits the cast-summary quill and closes the log.
// Called by Surface A's EndSession.
func (c *Cast) FinalizeQuill(reason RecallReason) {
	c.emitCastSummary(reason)
	c.quillWriter.Close()
	c.clearRecall()
}

// StoopCounter returns the current stoop count.
func (c *Cast) StoopCounter() int { return c.stoopCounter }

// AllowedStoops returns the count of allowed stoops.
func (c *Cast) AllowedStoops() int { return c.allowedStoops }

// ThwartedStoops returns the count of thwarted stoops.
func (c *Cast) ThwartedStoops() int { return c.thwartedStoops }

// Plan returns the cast plan.
func (c *Cast) Plan() *flightplan.CastPlan { return c.plan }

// Specs returns the loaded intent specs.
func (c *Cast) Specs() map[string]*spec.Spec { return c.specs }

// ── Tool definitions ─────────────────────────────────────────────────────────

// buildToolDefs builds the agent.ToolDef slice for allowed intents.
func (c *Cast) buildToolDefs() ([]agent.ToolDef, error) {
	var defs []agent.ToolDef
	for _, allowed := range c.plan.AllowedIntents {
		s, ok := c.specs[allowed.Intent]
		if !ok {
			continue
		}
		td := toolspec.FromSpec(s)
		defs = append(defs, agent.ToolDef{
			Name:        td.Name,
			Description: td.Description,
		})
	}
	return defs, nil
}

// ToolDefs returns the tool definitions for allowed intents (public accessor).
func (c *Cast) ToolDefs() []toolspec.ToolDef {
	var defs []toolspec.ToolDef
	for _, allowed := range c.plan.AllowedIntents {
		s, ok := c.specs[allowed.Intent]
		if !ok {
			continue
		}
		defs = append(defs, toolspec.FromSpec(s))
	}
	return defs
}

// ── Principal ────────────────────────────────────────────────────────────────

func (c *Cast) castPrincipal() pdpPrincipal {
	return pdpPrincipal{
		principalID: c.plan.Falconer + "/" + c.id,
		labels:      c.principalLabels(),
		workingDir:  c.castWorkingDir(),
		sessionID:   c.id,
	}
}

// principalLabels records the bird the plan declares and the model the
// agent runs (when the runtime knows it). They differ when an operator
// overrides the plan's bird.
func (c *Cast) principalLabels() []string {
	labels := []string{}
	if c.guard() {
		labels = append(labels, "mode:guard")
	}
	if c.plan.Bird != "" {
		labels = append(labels, "bird:"+c.plan.Bird)
	}
	if c.cfg.Model != "" {
		labels = append(labels, "model:"+c.cfg.Model)
	}
	return labels
}

func (c *Cast) castWorkingDir() string {
	return planWorkingDir(c.plan)
}

// NewResolverExecutor uses the same workspace as the cast's Cedar requests.
func NewResolverExecutor(plan *flightplan.CastPlan, specsDir string) *resolver.Resolver {
	if specsDir == "" {
		specsDir = filepath.Join("specs", "cli")
	}
	r := resolver.NewResolver(specsDir, planWorkingDir(plan))
	// Execute the same spec versions the cast evaluates policy against.
	// On error the resolver falls back to the latest format-0.2 specs,
	// and NewCast reports the same error.
	if specs, _, err := PlanSpecs(plan, specsDir); err == nil {
		r.SetSpecs(specs)
	}
	return r
}

// PlanSpecs loads the specs a cast plan pins: its allowed intents at their
// recorded versions (required), its omitted intents where present, and
// the latest version of any other intent at the same LKI format. Plans
// that record no intent versions use format 0.2.
func PlanSpecs(plan *flightplan.CastPlan, specsDir string) (map[string]*spec.Spec, string, error) {
	if specsDir == "" {
		cwd, _ := os.Getwd()
		specsDir = filepath.Join(cwd, "specs", "cli")
	}
	catalog, err := spec.LoadCatalog(specsDir)
	if err != nil {
		return nil, "", fmt.Errorf("load specs from %s: %w", specsDir, err)
	}
	pins := func(records []flightplan.IntentRecord) []spec.Pin {
		out := make([]spec.Pin, 0, len(records))
		for _, r := range records {
			out = append(out, spec.Pin{Intent: r.Intent, IntentVersion: r.IntentVersion})
		}
		return out
	}
	return catalog.SessionSpecs(pins(plan.AllowedIntents), pins(plan.OmittedIntents), flightplan.DefaultLKIVersion)
}

// FormatVersion is the LKI format version of the specs this cast runs.
func (c *Cast) FormatVersion() string { return c.formatVersion }

func planWorkingDir(plan *flightplan.CastPlan) string {
	for _, line := range strings.Split(plan.CedarPolicies.TenantTemplate, "\n") {
		if strings.HasPrefix(line, "// workspace: ") {
			path := strings.TrimPrefix(line, "// workspace: ")
			// Resolve symlinks so path comparisons work on macOS (/var → /private/var)
			if resolved, err := filepath.EvalSymlinks(path); err == nil {
				return resolved
			}
			return path
		}
	}
	return "/home/agent/workspace"
}

// ── Quill entry builders ─────────────────────────────────────────────────────

func (c *Cast) buildAllowEntry(stoop int, toolName string, params map[string]any, queries []PDPQuery, execResult intentstub.Result, start, end time.Time) *quill.Entry {
	e := c.buildDecisionEntry(stoop, toolName, params, queries)
	e.Execution = executionRecord(execResult, start, end)
	return e
}

// executionRecord is the Chapter 10.6 execution sub-record.
func executionRecord(execResult intentstub.Result, start, end time.Time) *quill.ExecutionRecord {
	r := &quill.ExecutionRecord{
		StartedAt:   quill.NowFrom(start),
		CompletedAt: quill.NowFrom(end),
		DurationMS:  end.Sub(start).Milliseconds() + execResult.DurationMS,
		Result:      "success",
	}
	if execResult.Error != nil {
		r.Result = "failure"
		r.Error = &quill.ExecutionError{
			Type:    "tool_invocation_failure",
			Message: execResult.Error.Error(),
		}
	}
	return r
}

// buildDecisionEntry records an allowed stoop's policy decision, without
// its execution.
func (c *Cast) buildDecisionEntry(stoop int, toolName string, params map[string]any, queries []PDPQuery) *quill.Entry {
	e := c.baseEntry(stoop, toolName, params)
	e.IntentOutcome = "Allow"

	for _, q := range queries {
		e.PDPDecisions = append(e.PDPDecisions, queryToDecisionRecord(q))
	}

	for _, q := range queries {
		actionName := q.Query.Action
		if i := strings.LastIndex(actionName, `"`); i > 0 {
			if j := strings.LastIndex(actionName[:i], `"`); j >= 0 {
				actionName = actionName[j+1 : i]
			}
		}
		e.ResolvedCapabilities = append(e.ResolvedCapabilities, quill.ResolvedCapability{
			Source:     q.CapabilitySource,
			ActionName: actionName,
			ResourceID: q.Query.Resource.ID,
		})
	}
	return e
}

// buildRejectEntry records a request refused for its inputs (RequestError).
func (c *Cast) buildRejectEntry(stoop int, toolName string, params map[string]any, reason string, start time.Time) *quill.Entry {
	e := c.baseEntry(stoop, toolName, params)
	e.IntentOutcome = "Error"
	now := quill.NowFrom(c.cfg.Now())
	e.Execution = &quill.ExecutionRecord{
		StartedAt:   quill.NowFrom(start),
		CompletedAt: now,
		Result:      "failure",
		Error:       &quill.ExecutionError{Type: "constraint_violation", Message: reason},
	}
	return e
}

func (c *Cast) buildThwartEntry(stoop int, toolName string, params map[string]any, queries []PDPQuery, reason string, start time.Time) *quill.Entry {
	e := c.baseEntry(stoop, toolName, params)
	e.IntentOutcome = "Deny"
	e.ObservedState = observedState(queries)

	for _, q := range queries {
		e.PDPDecisions = append(e.PDPDecisions, queryToDecisionRecord(q))
	}

	if reason != "" && len(e.PDPDecisions) == 0 {
		e.PDPDecisions = []quill.PDPDecisionRecord{{
			CapabilitySource:    "gauntlet",
			Decision:            "Deny",
			DeterminingPolicies: []string{reason},
		}}
	}
	return e
}

func (c *Cast) baseEntry(stoop int, toolName string, params map[string]any) *quill.Entry {
	return &quill.Entry{
		SchemaVersion: auditSchemaVersion(c.formatVersion),
		Timestamp:     quill.NowFrom(c.cfg.Now()),
		CastID:        c.quillCastID(),
		StoopNumber:   stoop,
		Principal: quill.PrincipalRecord{
			ID:        c.plan.Falconer + "/" + c.id,
			SessionID: c.id,
			Labels:    c.principalLabels(),
		},
		Intent: quill.IntentRecord{
			Name:    toolName,
			Version: c.intentVersion(toolName),
		},
		IntentParameters: params,
	}
}

func (c *Cast) intentVersion(intentName string) string {
	for _, allowed := range c.plan.AllowedIntents {
		if allowed.Intent == intentName {
			return allowed.IntentVersion
		}
	}
	return "unknown"
}

// emitQuill writes e. Schema 0.3 entries carry the session mode, and the
// first one of a continuing log carries its segment. The error matters
// only to chained (format 0.3) sessions, which fail closed on it.
func (c *Cast) emitQuill(e *quill.Entry) error {
	if c.chained() {
		e.SessionMode = "cast"
		if c.guard() {
			e.SessionMode = "guard"
		}
		if c.segment != nil {
			e.Segment, c.segment = c.segment, nil
		}
	}
	return c.quillWriter.Write(e)
}

func (c *Cast) emitCastSummary(reason RecallReason) {
	elapsed := c.cfg.Now().Sub(c.startTime).Milliseconds()
	e := &quill.Entry{
		SchemaVersion: auditSchemaVersion(c.formatVersion),
		Timestamp:     quill.NowFrom(c.cfg.Now()),
		CastID:        c.quillCastID(),
		Principal: quill.PrincipalRecord{
			ID:        c.plan.Falconer + "/" + c.id,
			SessionID: c.id,
			Labels:    c.principalLabels(),
		},
		EntryType:     "cast_summary",
		IntentOutcome: "Allow",
		CastSummary: &quill.CastSummaryRecord{
			TotalStoops:    c.stoopCounter,
			AllowedStoops:  c.allowedStoops,
			ThwartedStoops: c.thwartedStoops,
			RecallReason:   string(reason),
			DurationMS:     elapsed,
			Usage:          c.usageRecord(),
		},
	}
	if c.chained() {
		e.CastSummary.EntryCount = c.quillWriter.Count() + 1
	}
	c.emitQuill(e)
	if c.cfg.Verbose {
		fmt.Println(quill.SummaryLine(e))
	}
}

// ── Recall ────────────────────────────────────────────────────────────────────

// checkThwartRecall decides whether a thwarted stoop recalls the cast.
// evaluated holds the stoop's PDP queries (nil when the stoop was refused
// before policy evaluation, for example an unknown intent).
func (c *Cast) checkThwartRecall(evaluated []PDPQuery) RecallReason {
	ts := c.plan.Recall.AbortOnThwartedStoop
	if c.guard() || ts == nil || ts == false {
		return ""
	}
	if rules, ok := flightplan.ThwartRulesFrom(ts); ok {
		var denied []string
		for _, q := range evaluated {
			if !q.Decision.Allowed {
				denied = append(denied, bareAction(q.Query.Action))
			}
		}
		if flightplan.DecideThwart(rules, denied) == flightplan.ThwartAbort {
			return RecallThwartedStoop
		}
		return ""
	}
	switch v := ts.(type) {
	case bool:
		if v {
			return RecallThwartedStoop
		}
	case string:
		if v == "any" || v == "first" {
			return RecallThwartedStoop
		}
	}
	return ""
}

// bareAction strips the Cedar entity wrapper: Lki::Action::"Network::Outbound"
// → Network::Outbound.
func bareAction(action string) string {
	if i := strings.LastIndex(action, `"`); i > 0 {
		if j := strings.LastIndex(action[:i], `"`); j >= 0 {
			return action[j+1 : i]
		}
	}
	return action
}

// ── PDP record helpers ────────────────────────────────────────────────────────

func observedState(queries []PDPQuery) map[string]map[string]any {
	if len(queries) == 0 {
		return nil
	}
	state := make(map[string]map[string]any)
	for _, query := range queries {
		entity := query.Query.Resource
		state[fmt.Sprintf("%s::%q", entity.Type, entity.ID)] = entity.Attributes
	}
	return state
}

func queryToDecisionRecord(q PDPQuery) quill.PDPDecisionRecord {
	decision := "Deny"
	if q.Decision.Allowed {
		decision = "Allow"
	}
	return quill.PDPDecisionRecord{
		CapabilitySource: q.CapabilitySource,
		CedarRequest: quill.CedarRequest{
			Principal: fmt.Sprintf("%s::%q", q.Query.Principal.Type, q.Query.Principal.ID),
			Action:    q.Query.Action,
			Resource:  fmt.Sprintf("%s::%q", q.Query.Resource.Type, q.Query.Resource.ID),
			Context:   q.Query.Context,
		},
		Decision:             decision,
		DeterminingPolicies:  q.Decision.DeterminingPolicies,
		DeterminingReason:    strings.Join(q.Decision.Diagnostics, "; "),
		EvaluationDurationMS: q.DurationMS,
	}
}

// ── Utilities ─────────────────────────────────────────────────────────────────

// LoadCastPlan loads a cast plan YAML file.
func LoadCastPlan(path string) (*flightplan.CastPlan, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read cast plan %s: %w", path, err)
	}
	var plan flightplan.CastPlan
	if err := yaml.Unmarshal(data, &plan); err != nil {
		return nil, fmt.Errorf("parse cast plan: %w", err)
	}
	if plan.CastPlanVersion == "" {
		return nil, fmt.Errorf("not a valid cast plan (missing cast_plan_version)")
	}
	return &plan, nil
}

func (c *Cast) ID() string        { return c.id }
func (c *Cast) QuillPath() string { return filepath.Join(c.cfg.QuillDir, c.id+".jsonl") }

func randomCastID() string {
	b := make([]byte, 4)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func firstLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			if len(line) > 80 {
				return line[:77] + "..."
			}
			return line
		}
	}
	return s
}

// usageRecord summarizes reported usage and the budget for the cast
// summary quill; nil when nothing was reported and no budget applies.
func (c *Cast) usageRecord() *quill.UsageRecord {
	limit := c.plan.Runtime.CostLimitUnits
	if c.usage.Tokens() == 0 && c.usage.CostCents == 0 && limit == 0 {
		return nil
	}
	return &quill.UsageRecord{
		InputTokens:              c.usage.InputTokens,
		OutputTokens:             c.usage.OutputTokens,
		CacheCreationInputTokens: c.usage.CacheCreationInputTokens,
		CacheReadInputTokens:     c.usage.CacheReadInputTokens,
		CostCents:                c.usage.CostCents,
		BudgetLimit:              limit,
		BudgetResource:           c.plan.Runtime.CostLimitResource,
		BudgetExhausted:          c.budgetExhausted,
	}
}

// auditSchemaVersion is the quill schema_version for a session at the
// given LKI format. Format 0.2 sessions write audit schema 0.2.
func auditSchemaVersion(format string) string {
	switch format {
	case "0.3":
		return "0.3"
	default:
		return "0.2"
	}
}

// chained reports whether the session writes audit schema 0.3: a hash
// chained log whose writes fail closed.
func (c *Cast) chained() bool { return auditSchemaVersion(c.formatVersion) == "0.3" }

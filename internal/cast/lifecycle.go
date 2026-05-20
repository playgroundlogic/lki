package cast

import (
	"context"
	"crypto/rand"
	"encoding/hex"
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
	"github.com/playgroundlogic/lki/internal/spec"
	"github.com/playgroundlogic/lki/internal/toolspec"
)

// NewCast initializes a Cast from a cast plan.
// It loads specs, initializes the PDP, and opens the quill log.
func NewCast(plan *flightplan.CastPlan, cfg Config) (*Cast, error) {
	// Resolve defaults
	if cfg.CastID == "" {
		cfg.CastID = randomCastID()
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
		// Default: look for specs/cli/ relative to CWD
		cwd, _ := os.Getwd()
		cfg.SpecsDir = filepath.Join(cwd, "specs", "cli")
	}

	c := &Cast{
		cfg:  cfg,
		plan: plan,
		id:   cfg.CastID,
	}

	// Load Cedar policies from the cast plan
	// Merge safety floor + all baselines + tenant template
	policiesText := buildPoliciesText(plan)
	policies, err := pdp.LoadPolicies(policiesText)
	if err != nil {
		return nil, fmt.Errorf("NewCast: load policies: %w", err)
	}
	c.policies = policies

	// Schema from the first available projection (or empty schema)
	schemaText := ""
	if plan.CedarPolicies.SafetyFloor != "" {
		// Use a minimal schema stub; cedar-go evaluates without schema validation
		schemaText = "// schema for cast " + cfg.CastID
	}
	schema, err := pdp.LoadSchema(schemaText)
	if err != nil {
		return nil, fmt.Errorf("NewCast: load schema: %w", err)
	}
	c.schema = schema

	// Load LKI specs for PDP query construction
	allSpecs, err := spec.LoadDir(cfg.SpecsDir)
	if err != nil {
		return nil, fmt.Errorf("NewCast: load specs from %s: %w", cfg.SpecsDir, err)
	}
	c.specs = make(map[string]*spec.Spec, len(allSpecs))
	for _, s := range allSpecs {
		c.specs[s.Spec.Intent] = s
	}

	// Open quill log
	quillPath := filepath.Join(cfg.QuillDir, cfg.CastID+".jsonl")
	qw, err := quill.NewWriter(quillPath)
	if err != nil {
		return nil, fmt.Errorf("NewCast: open quill log: %w", err)
	}
	c.quillWriter = qw

	return c, nil
}

// buildPoliciesText merges the cast plan's Cedar policies into one text block.
func buildPoliciesText(plan *flightplan.CastPlan) string {
	var parts []string
	if plan.CedarPolicies.SafetyFloor != "" {
		parts = append(parts, "// Safety floor\n"+plan.CedarPolicies.SafetyFloor)
	}
	// Baselines sorted by intent name for determinism
	for _, allowed := range plan.AllowedIntents {
		if baseline, ok := plan.CedarPolicies.Baselines[allowed.Intent]; ok && baseline != "" {
			parts = append(parts, fmt.Sprintf("// Baseline: %s\n%s", allowed.Intent, baseline))
		}
	}
	if plan.CedarPolicies.TenantTemplate != "" {
		parts = append(parts, "// Tenant template\n"+plan.CedarPolicies.TenantTemplate)
	}
	return strings.Join(parts, "\n\n")
}

// Run executes the cast loop until recall.
// ag is the agent driving the cast. ctx can be cancelled for explicit recall.
func (c *Cast) Run(ctx context.Context, ag agent.Agent) (RecallReason, error) {
	c.startTime = c.cfg.Now()

	// Build tool definitions for allowed intents
	tools, err := c.buildToolDefs()
	if err != nil {
		return "", fmt.Errorf("Run: build tool defs: %w", err)
	}

	// Brief the agent
	if err := ag.Brief(c.plan.Quarry, tools); err != nil {
		return "", fmt.Errorf("Run: brief agent: %w", err)
	}

	if c.cfg.Verbose {
		fmt.Printf("cast/%s started  quarry: %s\n", c.id, firstLine(c.plan.Quarry))
	}

	var recall RecallReason

	for {
		// Check context cancellation (explicit recall)
		select {
		case <-ctx.Done():
			recall = RecallExplicit
			goto done
		default:
		}

		// Check timeout
		if c.plan.Runtime.TimeoutMS > 0 {
			elapsed := c.cfg.Now().Sub(c.startTime).Milliseconds()
			if elapsed >= c.plan.Runtime.TimeoutMS {
				recall = RecallTimeout
				goto done
			}
		}

		// Ask agent for next action
		action, err := ag.NextAction(ctx)
		if err != nil {
			return "", fmt.Errorf("Run: NextAction: %w", err)
		}

		if action.Done {
			recall = RecallAgentComplete
			goto done
		}

		// Process stoop
		reason, err := c.processStoop(ctx, ag, action)
		if err != nil {
			return "", fmt.Errorf("Run: stoop %d: %w", c.stoopCounter, err)
		}
		if reason != "" {
			recall = reason
			goto done
		}
	}

done:
	// Emit cast-summary quill
	c.emitCastSummary(recall)

	if c.cfg.Verbose {
		fmt.Printf("cast/%s recall  %s\n", c.id, recall)
	}

	c.quillWriter.Close()
	return recall, nil
}

// processStoop handles one tool call: increment counter, build PDP queries,
// evaluate, execute (or thwart), emit quill, check recall.
func (c *Cast) processStoop(ctx context.Context, ag agent.Agent, action agent.Action) (RecallReason, error) {
	c.stoopCounter++
	start := c.cfg.Now()

	// Resolve spec for the intent
	intentSpec, ok := c.specs[action.ToolName]
	if !ok {
		// Unknown intent — treat as a thwart
		e := c.buildThwartEntry(c.stoopCounter, action, nil, "unknown intent: "+action.ToolName, start)
		c.emitQuill(e)
		ag.Observe(agent.ActionResult{
			Thwarted:     true,
			ThwartReason: "unknown intent: " + action.ToolName,
		})
		// Check abort-on-thwart recall
		return c.checkThwartRecall(), nil
	}

	// Build PDP queries for this stoop
	principal := c.castPrincipal()
	queries, err := buildPDPQueries(intentSpec, action.Input, principal, c.id)
	if err != nil {
		return "", fmt.Errorf("buildPDPQueries(%s): %w", action.ToolName, err)
	}

	// Evaluate via PDP (atomicity: all must allow)
	evaluated, allAllow, err := EvaluateStoop(c, queries)
	if err != nil {
		return "", fmt.Errorf("EvaluateStoop(%s): %w", action.ToolName, err)
	}

	if !allAllow {
		// Thwarted stoop
		c.thwartedStoops++
		e := c.buildThwartEntry(c.stoopCounter, action, evaluated, "", start)
		c.emitQuill(e)

		// Build thwart reason from first denied query
		thwartReason := "Cedar Deny"
		for _, q := range evaluated {
			if !q.Decision.Allowed {
				if len(q.Decision.DeterminingPolicies) > 0 {
					thwartReason = "policy: " + strings.Join(q.Decision.DeterminingPolicies, ",")
				}
				break
			}
		}

		ag.Observe(agent.ActionResult{
			Thwarted:     true,
			ThwartReason: thwartReason,
		})

		if c.cfg.Verbose {
			fmt.Println(quill.SummaryLine(e))
		}

		return c.checkThwartRecall(), nil
	}

	// Stoop allowed — execute (stubbed) intent
	c.allowedStoops++
	execResult := c.cfg.Executor.Execute(action.ToolName, action.Input)
	end := c.cfg.Now()

	// Emit allow quill
	e := c.buildAllowEntry(c.stoopCounter, action, evaluated, execResult, start, end)
	c.emitQuill(e)

	ag.Observe(agent.ActionResult{
		Result: execResult.Output,
	})

	if c.cfg.Verbose {
		fmt.Println(quill.SummaryLine(e))
	}

	// Check stoop limit
	if c.plan.Runtime.StoopLimit > 0 && c.stoopCounter >= c.plan.Runtime.StoopLimit {
		return RecallStoopLimit, nil
	}

	return "", nil // continue
}

// buildToolDefs builds the agent.ToolDef slice for allowed intents.
func (c *Cast) buildToolDefs() ([]agent.ToolDef, error) {
	var defs []agent.ToolDef
	for _, allowed := range c.plan.AllowedIntents {
		s, ok := c.specs[allowed.Intent]
		if !ok {
			continue
		}
		td := toolspec.FromSpec(s)
		// Convert toolspec.ToolDef → agent.ToolDef
		defs = append(defs, agent.ToolDef{
			Name:        td.Name,
			Description: td.Description,
		})
	}
	return defs, nil
}

// castPrincipal returns the pdpPrincipal for this cast.
func (c *Cast) castPrincipal() pdpPrincipal {
	return pdpPrincipal{
		principalID: c.plan.Falconer + "/" + c.id,
		labels:      []string{},
		workingDir:  c.castWorkingDir(),
		sessionID:   c.id,
	}
}

// castWorkingDir extracts the workspace from the cast plan's tenant template.
func (c *Cast) castWorkingDir() string {
	// Try to find workspace comment in tenant template
	for _, line := range strings.Split(c.plan.CedarPolicies.TenantTemplate, "\n") {
		if strings.HasPrefix(line, "// workspace: ") {
			return strings.TrimPrefix(line, "// workspace: ")
		}
	}
	return "/home/agent/workspace" // fallback
}

// buildAllowEntry constructs an Allow quill entry.
func (c *Cast) buildAllowEntry(stoop int, action agent.Action, queries []PDPQuery, execResult intentstub.Result, start, end time.Time) *quill.Entry {
	e := c.baseEntry(stoop, action)
	e.IntentOutcome = "Allow"

	for _, q := range queries {
		e.PDPDecisions = append(e.PDPDecisions, queryToDecisionRecord(q))
	}

	e.Execution = &quill.ExecutionRecord{
		StartedAt:   quill.NowFrom(start),
		CompletedAt: quill.NowFrom(end),
		DurationMS:  end.Sub(start).Milliseconds() + execResult.DurationMS,
		Result:      "success",
	}
	if execResult.Error != nil {
		e.Execution.Result = "failure"
		e.Execution.Error = &quill.ExecutionError{
			Type:    "tool_invocation_failure",
			Message: execResult.Error.Error(),
		}
	}

	// Resolved capabilities summary
	for _, q := range queries {
		action := q.Query.Action
		// Strip quotes: Lki::Action::"Filesystem::Read" → Filesystem::Read
		if i := strings.LastIndex(action, `"`); i > 0 {
			if j := strings.LastIndex(action[:i], `"`); j >= 0 {
				action = action[j+1 : i]
			}
		}
		e.ResolvedCapabilities = append(e.ResolvedCapabilities, quill.ResolvedCapability{
			Source:     q.CapabilitySource,
			ActionName: action,
			ResourceID: q.Query.Resource.ID,
		})
	}

	return e
}

// buildThwartEntry constructs a Deny quill entry.
func (c *Cast) buildThwartEntry(stoop int, action agent.Action, queries []PDPQuery, reason string, start time.Time) *quill.Entry {
	e := c.baseEntry(stoop, action)
	e.IntentOutcome = "Deny"

	for _, q := range queries {
		e.PDPDecisions = append(e.PDPDecisions, queryToDecisionRecord(q))
	}

	if reason != "" && len(e.PDPDecisions) == 0 {
		// Add a synthetic PDP decision record for unknown-intent thwarts
		e.PDPDecisions = []quill.PDPDecisionRecord{{
			CapabilitySource:    "gauntlet",
			Decision:            "Deny",
			DeterminingPolicies: []string{reason},
		}}
	}

	return e
}

// baseEntry builds the common fields for a quill entry.
func (c *Cast) baseEntry(stoop int, action agent.Action) *quill.Entry {
	return &quill.Entry{
		SchemaVersion: "0.2",
		Timestamp:     quill.NowFrom(c.cfg.Now()),
		CastID:        c.id,
		StoopNumber:   stoop,
		Principal: quill.PrincipalRecord{
			ID:        c.plan.Falconer + "/" + c.id,
			SessionID: c.id,
			Labels:    []string{},
		},
		Intent: quill.IntentRecord{
			Name:    action.ToolName,
			Version: c.intentVersion(action.ToolName),
		},
		IntentParameters: action.Input,
	}
}

// intentVersion returns the version string for a named intent.
func (c *Cast) intentVersion(intentName string) string {
	for _, allowed := range c.plan.AllowedIntents {
		if allowed.Intent == intentName {
			return allowed.IntentVersion
		}
	}
	return "unknown"
}

// emitQuill appends an entry to the quill log and prints the summary line if verbose.
func (c *Cast) emitQuill(e *quill.Entry) {
	c.quillWriter.Write(e)
}

// emitCastSummary writes the final cast-level quill entry.
func (c *Cast) emitCastSummary(reason RecallReason) {
	elapsed := c.cfg.Now().Sub(c.startTime).Milliseconds()
	e := &quill.Entry{
		SchemaVersion: "0.2",
		Timestamp:     quill.NowFrom(c.cfg.Now()),
		CastID:        c.id,
		EntryType:     "cast_summary",
		IntentOutcome: "Allow",
		CastSummary: &quill.CastSummaryRecord{
			TotalStoops:    c.stoopCounter,
			AllowedStoops:  c.allowedStoops,
			ThwartedStoops: c.thwartedStoops,
			RecallReason:   string(reason),
			DurationMS:     elapsed,
		},
	}
	c.quillWriter.Write(e)

	if c.cfg.Verbose {
		fmt.Println(quill.SummaryLine(e))
	}
}

// queryToDecisionRecord converts a PDPQuery to a quill PDPDecisionRecord.
func queryToDecisionRecord(q PDPQuery) quill.PDPDecisionRecord {
	decision := "Deny"
	if q.Decision.Allowed {
		decision = "Allow"
	}

	// Build Cedar request summary
	actionStr := q.Query.Action
	principalStr := fmt.Sprintf("%s::%q", q.Query.Principal.Type, q.Query.Principal.ID)
	resourceStr := fmt.Sprintf("%s::%q", q.Query.Resource.Type, q.Query.Resource.ID)

	return quill.PDPDecisionRecord{
		CapabilitySource: q.CapabilitySource,
		CedarRequest: quill.CedarRequest{
			Principal: principalStr,
			Action:    actionStr,
			Resource:  resourceStr,
			Context:   q.Query.Context,
		},
		Decision:             decision,
		DeterminingPolicies:  q.Decision.DeterminingPolicies,
		DeterminingReason:    strings.Join(q.Decision.Diagnostics, "; "),
		EvaluationDurationMS: q.DurationMS,
	}
}

// checkThwartRecall returns RecallThwartedStoop if the cast plan's recall
// conditions require aborting on a thwarted stoop.
func (c *Cast) checkThwartRecall() RecallReason {
	ts := c.plan.Recall.AbortOnThwartedStoop
	if ts == nil || ts == false {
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

// ID returns the cast ID.
func (c *Cast) ID() string { return c.id }

// QuillPath returns the path of the cast's quill log.
func (c *Cast) QuillPath() string {
	return filepath.Join(c.cfg.QuillDir, c.id+".jsonl")
}

// randomCastID generates an 8-character random hex cast ID.
func randomCastID() string {
	b := make([]byte, 4)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// firstLine returns the first non-empty line of a string.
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

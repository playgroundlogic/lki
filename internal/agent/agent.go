package agent

import "context"

// Agent is the interface between the gauntlet runtime and an LLM backend.
// The gauntlet drives the agent through a cast:
//  1. Brief: give the agent its quarry and tool list at cast start
//  2. NextAction: ask what to do next (a tool call, or done)
//  3. Observe: give the agent the result of its last tool call
//
// Session 3 provides ScriptedAgent (testing). Session 4 provides
// AnthropicAgent (real Claude API).
type Agent interface {
	// Brief gives the agent its quarry and available tool definitions.
	// Called once at the start of each cast.
	Brief(quarry string, tools []ToolDef) error

	// NextAction returns the agent's next intended action.
	// Returns Action{Done: true} when the agent considers the cast complete.
	// Blocks until the agent has decided.
	NextAction(ctx context.Context) (Action, error)

	// Observe delivers the result of the agent's last tool call back to it.
	// For allowed stoops: Result carries the (possibly stubbed) intent result.
	// For thwarted stoops: Thwarted is true and ThwartReason explains why.
	Observe(result ActionResult) error
}

// Action is one decision from the agent: either a tool call or done.
type Action struct {
	// Done is true when the agent considers the cast complete.
	Done bool
	// ToolName is the intent name being invoked (when Done is false).
	ToolName string
	// Input holds the tool call parameters (maps to intent signature inputs).
	Input map[string]any
}

// ActionResult delivers the outcome of an Action back to the agent.
type ActionResult struct {
	// Thwarted is true when Cedar denied the action.
	Thwarted bool
	// Result is the intent's (possibly stubbed) return value (when not Thwarted).
	Result any
	// ThwartReason is a human-readable explanation (when Thwarted is true).
	ThwartReason string
}

// ToolDef is a minimal provider-neutral tool definition for the Agent interface.
// The full Anthropic-specific form lives in internal/toolspec; this is the
// stripped form the Agent interface needs.
type ToolDef struct {
	Name        string
	Description string
	InputSchema map[string]any // JSON Schema object
}

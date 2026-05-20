package agent

import (
	"context"
	"fmt"
	"sync"
)

// ScriptedAgent is an Agent implementation that returns a predetermined
// sequence of Actions. Used for testing and demos without a real LLM.
//
// The script is provided at construction. NextAction cycles through
// the script in order; after the last scripted action, it returns Done.
// Observe calls are recorded but do not affect the script.
type ScriptedAgent struct {
	mu       sync.Mutex
	briefed  bool
	script   []Action
	pos      int
	observed []ActionResult
}

// NewScriptedAgent creates a ScriptedAgent with the given script.
// The script is the sequence of Actions the agent will return from NextAction.
// The final Done action can be omitted — the agent automatically returns Done
// after the last scripted action.
func NewScriptedAgent(script []Action) *ScriptedAgent {
	return &ScriptedAgent{script: script}
}

// Brief records that the agent was briefed. Scripted agents don't use the
// quarry or tool list, but validation ensures the gauntlet calls Brief once.
func (a *ScriptedAgent) Brief(quarry string, tools []ToolDef) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.briefed {
		return fmt.Errorf("ScriptedAgent: Brief called more than once")
	}
	a.briefed = true
	return nil
}

// NextAction returns the next action from the script.
// Returns Action{Done: true} after the script is exhausted.
func (a *ScriptedAgent) NextAction(_ context.Context) (Action, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.briefed {
		return Action{}, fmt.Errorf("ScriptedAgent: NextAction called before Brief")
	}
	if a.pos >= len(a.script) {
		return Action{Done: true}, nil
	}
	action := a.script[a.pos]
	a.pos++
	return action, nil
}

// Observe records the result for test assertions. Does not affect the script.
func (a *ScriptedAgent) Observe(result ActionResult) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.observed = append(a.observed, result)
	return nil
}

// ObservedResults returns all ActionResults passed to Observe, in order.
// Used in tests to verify what the agent was told.
func (a *ScriptedAgent) ObservedResults() []ActionResult {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]ActionResult, len(a.observed))
	copy(out, a.observed)
	return out
}

// ScriptPos returns the current position in the script (for testing).
func (a *ScriptedAgent) ScriptPos() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.pos
}

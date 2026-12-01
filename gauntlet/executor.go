package gauntlet

import (
	"github.com/playgroundlogic/lki/internal/cast"
	"github.com/playgroundlogic/lki/internal/intentstub"
)

// Executor runs an intent the gauntlet has already authorized. It must not
// make its own policy decisions.
type Executor interface {
	Execute(intent string, params map[string]any) ExecResult
}

// ExecResult is the outcome of executing an intent.
type ExecResult struct {
	// Output is the intent's result; its shape depends on the intent.
	Output any
	// DurationMS is how long execution took.
	DurationMS int64
	// Error is non-nil when execution failed (distinct from a policy denial).
	Error error
}

// NewResolverExecutor returns the LKI resolver: it runs authorized intents
// as real commands in the plan's workspace, using the specs in specsDir
// (default ./specs/cli).
func NewResolverExecutor(plan *Plan, specsDir string) Executor {
	return fromInternal{cast.NewResolverExecutor(plan.p, specsDir)}
}

// NewStubExecutor returns an executor with canned results and no side
// effects, for tests and dry runs.
func NewStubExecutor() Executor {
	return fromInternal{&intentstub.StubExecutor{}}
}

// fromInternal presents an internal executor as an Executor.
type fromInternal struct{ e intentstub.IntentExecutor }

func (f fromInternal) Execute(intent string, params map[string]any) ExecResult {
	r := f.e.Execute(intent, params)
	return ExecResult{Output: r.Output, DurationMS: r.DurationMS, Error: r.Error}
}

// toInternal presents an Executor to the cast runtime.
type toInternal struct{ e Executor }

func (t toInternal) Execute(intent string, params map[string]any) intentstub.Result {
	r := t.e.Execute(intent, params)
	return intentstub.Result{Output: r.Output, DurationMS: r.DurationMS, Error: r.Error}
}

// internalExecutor unwraps executors the gauntlet created itself.
func internalExecutor(e Executor) intentstub.IntentExecutor {
	switch v := e.(type) {
	case nil:
		return nil
	case fromInternal:
		return v.e
	}
	return toInternal{e}
}

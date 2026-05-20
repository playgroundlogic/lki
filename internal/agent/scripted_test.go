package agent_test

import (
	"context"
	"testing"

	"github.com/playgroundlogic/lki/internal/agent"
)

func TestScriptedAgent_BasicFlow(t *testing.T) {
	script := []agent.Action{
		{ToolName: "read_file", Input: map[string]any{"path": "/tmp/test.txt"}},
		{ToolName: "write_file", Input: map[string]any{"path": "/tmp/out.txt", "content": "hello"}},
		{Done: true},
	}

	a := agent.NewScriptedAgent(script)
	ctx := context.Background()

	// Must brief before NextAction
	if err := a.Brief("Do something", []agent.ToolDef{}); err != nil {
		t.Fatalf("Brief: %v", err)
	}

	// First action
	action, err := a.NextAction(ctx)
	if err != nil {
		t.Fatalf("NextAction: %v", err)
	}
	if action.Done {
		t.Error("first action should not be Done")
	}
	if action.ToolName != "read_file" {
		t.Errorf("ToolName: got %q, want read_file", action.ToolName)
	}

	// Observe the result
	if err := a.Observe(agent.ActionResult{Result: "file content"}); err != nil {
		t.Fatalf("Observe: %v", err)
	}

	// Second action
	action, _ = a.NextAction(ctx)
	if action.ToolName != "write_file" {
		t.Errorf("second action ToolName: got %q", action.ToolName)
	}

	// Third action (explicit Done in script)
	action, _ = a.NextAction(ctx)
	if !action.Done {
		t.Error("third action should be Done")
	}

	// Observed results accessible
	obs := a.ObservedResults()
	if len(obs) != 1 {
		t.Errorf("ObservedResults: got %d, want 1", len(obs))
	}
}

func TestScriptedAgent_AutoDoneAfterScript(t *testing.T) {
	// Script without explicit Done action
	script := []agent.Action{
		{ToolName: "read_file", Input: map[string]any{"path": "/tmp/f"}},
	}
	a := agent.NewScriptedAgent(script)
	a.Brief("test", nil)
	ctx := context.Background()

	a.NextAction(ctx) // consume the one action
	// Should auto-return Done
	action, err := a.NextAction(ctx)
	if err != nil {
		t.Fatalf("NextAction: %v", err)
	}
	if !action.Done {
		t.Error("should return Done after script exhausted")
	}
}

func TestScriptedAgent_BriefOnce(t *testing.T) {
	a := agent.NewScriptedAgent(nil)
	if err := a.Brief("test", nil); err != nil {
		t.Fatalf("first Brief: %v", err)
	}
	if err := a.Brief("test", nil); err == nil {
		t.Error("second Brief should return error")
	}
}

func TestScriptedAgent_NextActionBeforeBrief(t *testing.T) {
	a := agent.NewScriptedAgent(nil)
	_, err := a.NextAction(context.Background())
	if err == nil {
		t.Error("NextAction before Brief should return error")
	}
}

func TestScriptedAgent_ThwartedObservation(t *testing.T) {
	script := []agent.Action{
		{ToolName: "fetch_url", Input: map[string]any{"url": "https://example.com"}},
	}
	a := agent.NewScriptedAgent(script)
	a.Brief("test", nil)
	a.NextAction(context.Background())
	a.Observe(agent.ActionResult{
		Thwarted:     true,
		ThwartReason: "network not permitted",
	})

	obs := a.ObservedResults()
	if len(obs) != 1 {
		t.Fatalf("ObservedResults: got %d", len(obs))
	}
	if !obs[0].Thwarted {
		t.Error("observed result should be thwarted")
	}
	if obs[0].ThwartReason != "network not permitted" {
		t.Errorf("ThwartReason: got %q", obs[0].ThwartReason)
	}
}

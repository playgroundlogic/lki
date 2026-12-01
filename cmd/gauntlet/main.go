// Package main is the entrypoint for the gauntlet cast execution runtime.
//
// gauntlet executes LKI casts: it consumes a compiled cast plan, drives an
// agent through the run loop, enforces Cedar policy on every stoop, and emits
// quill audit log entries.
//
// The cast command is a test harness: it runs a scripted agent (no model)
// with the LKI resolver. lki-agent is the LLM-driven runner (#66).
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/playgroundlogic/lki/internal/agent"
	"github.com/playgroundlogic/lki/internal/cast"
	"github.com/playgroundlogic/lki/internal/version"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		version.Print("gauntlet")
		return
	}
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	switch os.Args[1] {
	case "cast":
		runCast(os.Args[2:])
	case "quills":
		runQuills(os.Args[2:])
	case "recall":
		runRecall(os.Args[2:])
	case "mcp":
		runMCP(os.Args[2:])
	default:
		fmt.Fprintf(os.Stderr, "gauntlet: unknown command %q\n", os.Args[1])
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "Usage: gauntlet <command> [flags]")
	fmt.Fprintln(os.Stderr, "")
	fmt.Fprintln(os.Stderr, "Commands:")
	fmt.Fprintln(os.Stderr, "  cast    Execute a cast from a cast plan")
	fmt.Fprintln(os.Stderr, "  quills  Show quill entries for a cast")
	fmt.Fprintln(os.Stderr, "  recall  Recall a running cast before its next stoop")
	fmt.Fprintln(os.Stderr, "  mcp     Serve a session's intents as an MCP server over stdio")
}

// runCast executes the `gauntlet cast` subcommand.
func runCast(args []string) {
	fs := flag.NewFlagSet("cast", flag.ExitOnError)
	planPath := fs.String("plan", "", "Path to cast plan YAML (required)")
	specsDir := fs.String("specs-dir", "", "LKI specs directory (default: ./specs/cli)")
	quillDir := fs.String("quill-dir", ".lki/quills", "Quill log directory")
	script := fs.String("script", "", "Scripted agent JSON file")
	castID := fs.String("cast-id", "", "Override cast ID (default: random)")

	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: gauntlet cast [flags]\n\n")
		fmt.Fprintf(os.Stderr, "Execute a scripted cast from a compiled cast plan. This is a test\n")
		fmt.Fprintf(os.Stderr, "harness: the agent replays --script and calls no model. For an\n")
		fmt.Fprintf(os.Stderr, "LLM-driven cast, use lki-agent.\n\n")
		fmt.Fprintf(os.Stderr, "Flags:\n")
		fs.PrintDefaults()
	}

	fs.Parse(args)

	if *planPath == "" {
		fmt.Fprintln(os.Stderr, "gauntlet cast: --plan is required")
		fs.Usage()
		os.Exit(2)
	}

	// Load cast plan
	plan, err := cast.LoadCastPlan(*planPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gauntlet: %v\n", err)
		os.Exit(1)
	}

	// Load the scripted agent.
	var ag agent.Agent
	if *script != "" {
		ag, err = loadScriptedAgent(*script)
		if err != nil {
			fmt.Fprintf(os.Stderr, "gauntlet: load script: %v\n", err)
			os.Exit(1)
		}
	} else {
		// Default: empty script (agent says Done immediately)
		ag = agent.NewScriptedAgent(nil)
	}

	cfg := cast.Config{
		CastID:   *castID,
		SpecsDir: *specsDir,
		QuillDir: *quillDir,
		Verbose:  true,
		Executor: cast.NewResolverExecutor(plan, *specsDir),
	}

	c, err := cast.NewCast(plan, cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gauntlet: %v\n", err)
		os.Exit(1)
	}

	fmt.Fprintf(os.Stderr, "gauntlet: cast %s starting (quill log: %s)\n", c.ID(), c.QuillPath())

	ctx, interrupted := interruptContext("gauntlet")
	reason, err := c.Run(ctx, ag)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gauntlet: cast error: %v\n", err)
		os.Exit(1)
	}

	fmt.Fprintf(os.Stderr, "gauntlet: cast %s finished: %s\n", c.ID(), reason)
	if interrupted() {
		os.Exit(130)
	}
}

// interruptContext returns a context cancelled by the first SIGINT or
// SIGTERM, so the cast can end with a summary quill; a second signal
// kills the process as usual. interrupted reports whether a signal came.
func interruptContext(prog string) (ctx context.Context, interrupted func() bool) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	go func() {
		<-ctx.Done()
		stop()
		fmt.Fprintf(os.Stderr, "\n%s: interrupted; ending the cast (interrupt again to exit now)\n", prog)
	}()
	return ctx, func() bool { return ctx.Err() != nil }
}

// runRecall executes the `gauntlet recall` subcommand.
func runRecall(args []string) {
	fs := flag.NewFlagSet("recall", flag.ExitOnError)
	castID := fs.String("cast", "", "Cast ID to recall (required)")
	quillDir := fs.String("quill-dir", ".lki/quills", "Quill log directory of the running cast")
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: gauntlet recall --cast <id> [flags]\n\n")
		fmt.Fprintf(os.Stderr, "Recall a running cast. It stops before its next stoop and records\n")
		fmt.Fprintf(os.Stderr, "recall reason \"explicit\". A cast whose plan sets abort_on.explicit: false\n")
		fmt.Fprintf(os.Stderr, "ignores the request.\n\nFlags:\n")
		fs.PrintDefaults()
	}
	fs.Parse(args)
	if *castID == "" {
		fmt.Fprintln(os.Stderr, "gauntlet recall: --cast is required")
		fs.Usage()
		os.Exit(2)
	}
	if err := cast.RequestRecall(*quillDir, *castID); err != nil {
		fmt.Fprintf(os.Stderr, "gauntlet recall: %v\n", err)
		os.Exit(1)
	}
	fmt.Fprintf(os.Stderr, "gauntlet: recall requested for cast %s; it stops before its next stoop\n", *castID)
}

// loadScriptedAgent parses a JSON file containing a scripted agent sequence.
// Format: [{"tool_name": "read_file", "input": {"path": "/tmp/f"}}, ...]
func loadScriptedAgent(path string) (*agent.ScriptedAgent, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var raw []struct {
		ToolName string         `json:"tool_name"`
		Input    map[string]any `json:"input"`
		Done     bool           `json:"done"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse script: %w", err)
	}

	script := make([]agent.Action, len(raw))
	for i, r := range raw {
		script[i] = agent.Action{
			Done:     r.Done,
			ToolName: r.ToolName,
			Input:    r.Input,
		}
	}
	return agent.NewScriptedAgent(script), nil
}

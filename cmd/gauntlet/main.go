// Package main is the entrypoint for the gauntlet cast execution runtime.
//
// gauntlet executes LKI casts: it consumes a compiled cast plan, drives an
// agent through the run loop, enforces Cedar policy on every stoop, and emits
// quill audit log entries.
//
// Session 3: scripted agent + stubbed intent execution.
// Session 4: real Anthropic agent + real resolver pipeline.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/playgroundlogic/lki/internal/agent"
	"github.com/playgroundlogic/lki/internal/cast"
	"github.com/playgroundlogic/lki/internal/quill"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	switch os.Args[1] {
	case "cast":
		runCast(os.Args[2:])
	case "quills":
		runQuills(os.Args[2:])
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
}

// runCast executes the `gauntlet cast` subcommand.
func runCast(args []string) {
	fs := flag.NewFlagSet("cast", flag.ExitOnError)
	planPath := fs.String("plan", "", "Path to cast plan YAML (required)")
	specsDir := fs.String("specs-dir", "", "LKI specs directory (default: ./specs/cli)")
	quillDir := fs.String("quill-dir", ".lki/quills", "Quill log directory")
	script := fs.String("script", "", "Scripted agent JSON file (for Session 3 testing)")
	castID := fs.String("cast-id", "", "Override cast ID (default: random)")

	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: gauntlet cast [flags]\n\n")
		fmt.Fprintf(os.Stderr, "Execute a cast from a compiled cast plan.\n\n")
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

	// Load agent script (Session 3: scripted; Session 4: real agent)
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
	}

	c, err := cast.NewCast(plan, cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gauntlet: %v\n", err)
		os.Exit(1)
	}

	fmt.Fprintf(os.Stderr, "gauntlet: cast %s starting (quill log: %s)\n", c.ID(), c.QuillPath())

	reason, err := c.Run(context.Background(), ag)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gauntlet: cast error: %v\n", err)
		os.Exit(1)
	}

	fmt.Fprintf(os.Stderr, "gauntlet: cast %s finished: %s\n", c.ID(), reason)
}

// runQuills executes the `gauntlet quills` subcommand.
func runQuills(args []string) {
	fs := flag.NewFlagSet("quills", flag.ExitOnError)
	castIDFlag := fs.String("cast", "", "Cast ID to show quills for (required)")
	quillDir := fs.String("quill-dir", ".lki/quills", "Quill log directory")
	jsonFlag := fs.Bool("json", false, "Output raw JSONL")

	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: gauntlet quills [flags]\n\n")
		fmt.Fprintf(os.Stderr, "Show quill entries for a cast.\n\n")
		fmt.Fprintf(os.Stderr, "Flags:\n")
		fs.PrintDefaults()
	}

	fs.Parse(args)

	if *castIDFlag == "" {
		fmt.Fprintln(os.Stderr, "gauntlet quills: --cast is required")
		fs.Usage()
		os.Exit(2)
	}

	path := fmt.Sprintf("%s/%s.jsonl", *quillDir, *castIDFlag)
	entries, err := quill.ReadAll(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gauntlet: %v\n", err)
		os.Exit(1)
	}

	for _, e := range entries {
		if *jsonFlag {
			data, _ := json.Marshal(e)
			fmt.Println(string(data))
		} else {
			fmt.Println(quill.SummaryLine(e))
		}
	}

	fmt.Fprintf(os.Stderr, "gauntlet: %d quill entries for cast/%s\n", len(entries), *castIDFlag)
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

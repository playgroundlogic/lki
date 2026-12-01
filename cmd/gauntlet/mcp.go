package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/playgroundlogic/lki/gauntlet"
	"github.com/playgroundlogic/lki/internal/mcpserver"
	"github.com/playgroundlogic/lki/internal/version"
)

// runMCP executes the `gauntlet mcp` subcommand: one Surface A session
// served over MCP on stdin/stdout (#57). stdout carries only the protocol;
// everything else goes to stderr.
func runMCP(args []string) {
	fs := flag.NewFlagSet("mcp", flag.ExitOnError)
	planPath := fs.String("plan", "", "Compiled guard or cast plan (required)")
	specsDir := fs.String("specs-dir", "", "LKI specs directory (default: ./specs/cli)")
	quillDir := fs.String("quill-dir", ".lki/quills", "Quill log directory")
	sessionID := fs.String("session-id", "", "Override the session ID (default: random)")
	model := fs.String("model", "", "Model the connecting agent runs, recorded as a model:<id> quill label")
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: gauntlet mcp --plan <plan.yaml> [flags]\n\n")
		fmt.Fprintf(os.Stderr, "Serve the plan's intents as MCP tools over stdio. Every tools/call is\n")
		fmt.Fprintf(os.Stderr, "checked against Cedar policy, executed by the resolver if allowed, and\n")
		fmt.Fprintf(os.Stderr, "quilled. A guard plan (flightplan-compile --guard) is the usual input; a\n")
		fmt.Fprintf(os.Stderr, "cast plan works until the cast is recalled, after which calls fail with\n")
		fmt.Fprintf(os.Stderr, "the recall reason. MCP carries no model usage, so a cast budget isn't\n")
		fmt.Fprintf(os.Stderr, "enforced.\n\nFlags:\n")
		fs.PrintDefaults()
	}
	fs.Parse(args)
	if *planPath == "" {
		fmt.Fprintln(os.Stderr, "gauntlet mcp: --plan is required")
		fs.Usage()
		os.Exit(2)
	}

	plan, err := gauntlet.LoadPlan(*planPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gauntlet mcp: %v\n", err)
		os.Exit(1)
	}
	s, err := gauntlet.StartSession(gauntlet.SessionConfig{
		Plan:     plan,
		SpecsDir: *specsDir,
		QuillDir: *quillDir,
		CastID:   *sessionID,
		Model:    *model,
		Executor: gauntlet.NewResolverExecutor(plan, *specsDir),
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "gauntlet mcp: %v\n", err)
		os.Exit(1)
	}
	fmt.Fprintf(os.Stderr, "gauntlet mcp: session %s serving on stdio (quill log: %s)\n", s.CastID(), s.QuillPath())

	ctx, interrupted := interruptContext("gauntlet mcp")
	srv := mcpserver.New(s, "lki-gauntlet", version.Current())
	serveErr := srv.Serve(ctx, os.Stdin, os.Stdout, func() gauntlet.RecallReason {
		if interrupted() {
			return s.InterruptReason()
		}
		return "" // client disconnected: the session's default end reason
	})
	if sum, ok := srv.Summary(); ok {
		fmt.Fprintf(os.Stderr, "gauntlet mcp: session %s ended: %s (%d allowed, %d thwarted)\n",
			sum.CastID, sum.RecallReason, sum.AllowedStoops, sum.ThwartedStoops)
	}
	if serveErr != nil {
		fmt.Fprintf(os.Stderr, "gauntlet mcp: %v\n", serveErr)
		os.Exit(1)
	}
	if interrupted() {
		os.Exit(130)
	}
}

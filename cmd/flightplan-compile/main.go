// Package main is the entrypoint for flightplan-compile.
//
// flightplan-compile translates a flight plan YAML file into a cast plan
// that the gauntlet runtime can execute. It is a pure transformation:
// no external services, no Cedar evaluation, no agent invocation.
//
// The flight plan format is specified in format/flight-plan/v0.1/FLIGHT_PLAN_FORMAT.md.
// The cast plan format is specified in the "Compilation contract" section
// of that document.
package main

import (
	"errors"
	"flag"
	"fmt"
	"github.com/playgroundlogic/lki/internal/version"
	"os"
	"path/filepath"

	"github.com/playgroundlogic/lki/internal/flightplan"
)

func main() {
	fs := flag.NewFlagSet("flightplan-compile", flag.ExitOnError)
	specsDir := fs.String("specs-dir", "", "LKI specs directory (default: ./specs/cli)")
	output := fs.String("output", "", "File to write the compiled cast plan to (default: stdout). Not the agent's workspace: that is scope.workspace in the flight plan")
	format := fs.String("format", "yaml", "Output format: yaml or json")
	strict := fs.Bool("strict", false, "Treat warnings as errors")
	guard := fs.Bool("guard", false, "Compile a guard plan: scope and falconer only, for an always-on guard-mode session with no quarry, budget or recall")
	workspace := fs.String("workspace", "", "Override scope.workspace with this directory (scope.git.repo moves with it when it named the same path)")
	showVersion := fs.Bool("version", false, "Print version and exit")

	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: flightplan-compile [flags] <flight-plan.yaml>\n\n")
		fmt.Fprintf(os.Stderr, "Compiles an LKI flight plan to a cast plan.\n")
		fmt.Fprintf(os.Stderr, "--output only chooses where the cast plan file is written. The agent's\n")
		fmt.Fprintf(os.Stderr, "workspace comes from scope.workspace in the flight plan.\n\n")
		fmt.Fprintf(os.Stderr, "Flags:\n")
		fs.PrintDefaults()
	}

	if err := fs.Parse(os.Args[1:]); err != nil {
		os.Exit(2)
	}

	if *showVersion {
		version.Print("flightplan-compile")
		return
	}

	args := fs.Args()
	if len(args) == 0 {
		fs.Usage()
		os.Exit(2)
	}
	if len(args) > 1 {
		fmt.Fprintln(os.Stderr, "flightplan-compile: only one flight plan file accepted")
		os.Exit(2)
	}

	planPath := args[0]

	// Resolve specs directory
	sd := *specsDir
	if sd == "" {
		// Default: look for specs/cli/ relative to CWD
		cwd, err := os.Getwd()
		if err != nil {
			fmt.Fprintf(os.Stderr, "flightplan-compile: getwd: %v\n", err)
			os.Exit(1)
		}
		sd = filepath.Join(cwd, "specs", "cli")
	}

	// Parse flight plan
	fp, err := flightplan.LoadFile(planPath)
	if err == nil && *workspace != "" {
		err = fp.OverrideWorkspace(*workspace)
	}
	if err != nil {
		if errors.Is(err, flightplan.ErrUnsupportedFlightPlanVersion) {
			fmt.Fprintf(os.Stderr, "flightplan-compile: unsupported flight plan version: %v\n", err)
		} else {
			fmt.Fprintf(os.Stderr, "flightplan-compile: %v\n", err)
		}
		os.Exit(1)
	}

	// Compile
	cfg := flightplan.CompileConfig{
		SpecsDir:        sd,
		CompilerVersion: version.Current(),
		Strict:          *strict,
		Guard:           *guard,
	}

	plan, err := flightplan.Compile(fp, cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "flightplan-compile: %v\n", err)
		os.Exit(1)
	}

	// Emit
	var emitFmt flightplan.EmitFormat
	switch *format {
	case "json":
		emitFmt = flightplan.EmitJSON
	case "yaml", "":
		emitFmt = flightplan.EmitYAML
	default:
		fmt.Fprintf(os.Stderr, "flightplan-compile: unknown format %q (use yaml or json)\n", *format)
		os.Exit(2)
	}

	data, err := flightplan.EmitCastPlan(plan, emitFmt)
	if err != nil {
		fmt.Fprintf(os.Stderr, "flightplan-compile: emit: %v\n", err)
		os.Exit(1)
	}

	// Write output
	if *output == "" || *output == "-" {
		_, err = os.Stdout.Write(data)
	} else {
		err = os.WriteFile(*output, data, 0644)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "flightplan-compile: write output: %v\n", err)
		os.Exit(1)
	}

	// Summary to stderr (matches cedar-from-lki style)
	for _, w := range plan.Warnings {
		fmt.Fprintf(os.Stderr, "flightplan-compile: %s\n", w)
	}
	fmt.Fprintf(os.Stderr, "flightplan-compile: %d intent(s) allowed, %d omitted\n",
		len(plan.AllowedIntents), len(plan.OmittedIntents))
}

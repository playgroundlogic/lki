// Package main is the entrypoint for tools-from-lki.
//
// Emits Anthropic-compatible tool definitions from LKI specs or a cast plan.
// See README.md for usage.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"github.com/playgroundlogic/lki/internal/version"
	"os"
	"path/filepath"
	"sort"

	"github.com/anthropics/anthropic-sdk-go"
	"gopkg.in/yaml.v3"

	"github.com/playgroundlogic/lki/internal/flightplan"
	"github.com/playgroundlogic/lki/internal/spec"
	"github.com/playgroundlogic/lki/internal/toolspec"
)

func main() {
	fs := flag.NewFlagSet("tools-from-lki", flag.ExitOnError)
	specsDir := fs.String("specs-dir", "", "Load all specs from this directory")
	castPlan := fs.String("cast-plan", "", "Load cast plan and emit only allowed intents")
	specsBase := fs.String("specs-base", "", "Specs directory for resolving cast plan intents (default: ./specs/cli)")
	formatVersion := fs.String("format-version", "0.2", "With --specs-dir, emit the latest spec of each intent at this lki_version")
	pretty := fs.Bool("pretty", false, "Indent JSON output")
	count := fs.Bool("count", false, "Print tool count to stderr")

	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: tools-from-lki [flags]\n\n")
		fmt.Fprintf(os.Stderr, "Emit Anthropic-compatible tool definitions from LKI specs.\n\n")
		fmt.Fprintf(os.Stderr, "Flags:\n")
		fs.PrintDefaults()
	}

	showVersion := fs.Bool("version", false, "Print tool and LKI format versions")
	if err := fs.Parse(os.Args[1:]); err != nil {
		os.Exit(2)
	}
	if *showVersion {
		version.Print("tools-from-lki")
		return
	}

	if *specsDir == "" && *castPlan == "" {
		fmt.Fprintln(os.Stderr, "tools-from-lki: one of --specs-dir or --cast-plan is required")
		fs.Usage()
		os.Exit(2)
	}
	if *specsDir != "" && *castPlan != "" {
		fmt.Fprintln(os.Stderr, "tools-from-lki: --specs-dir and --cast-plan are mutually exclusive")
		os.Exit(2)
	}

	var defs []toolspec.ToolDef
	var err error

	if *specsDir != "" {
		defs, err = defsFromSpecsDir(*specsDir, *formatVersion)
	} else {
		base := *specsBase
		if base == "" {
			cwd, _ := os.Getwd()
			base = filepath.Join(cwd, "specs", "cli")
		}
		defs, err = defsFromCastPlan(*castPlan, base)
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "tools-from-lki: %v\n", err)
		os.Exit(1)
	}

	if len(defs) == 0 {
		fmt.Fprintln(os.Stderr, "tools-from-lki: no tool definitions produced")
		os.Exit(1)
	}

	// Sort alphabetically by name for deterministic output
	sort.Slice(defs, func(i, j int) bool {
		return defs[i].Name < defs[j].Name
	})

	if *count {
		fmt.Fprintf(os.Stderr, "tools-from-lki: %d tool definition(s)\n", len(defs))
	}

	tools := toolspec.ToAnthropicTools(defs)
	if err := emitTools(tools, *pretty); err != nil {
		fmt.Fprintf(os.Stderr, "tools-from-lki: emit: %v\n", err)
		os.Exit(1)
	}
}

func defsFromSpecsDir(dir, format string) ([]toolspec.ToolDef, error) {
	catalog, err := spec.LoadCatalog(dir)
	if err != nil {
		return nil, fmt.Errorf("load specs from %s: %w", dir, err)
	}
	specs := catalog.LatestList(format)
	if len(specs) == 0 {
		return nil, fmt.Errorf("no specs at lki_version %s found in %s", format, dir)
	}
	return toolspec.FromSpecs(specs), nil
}

func defsFromCastPlan(planPath, specsBase string) ([]toolspec.ToolDef, error) {
	// Load the cast plan to get its allowed_intents list.
	plan, err := loadCastPlan(planPath)
	if err != nil {
		return nil, fmt.Errorf("load cast plan %s: %w", planPath, err)
	}

	if len(plan.AllowedIntents) == 0 {
		return nil, fmt.Errorf("cast plan has no allowed_intents")
	}

	// Resolve the intent versions the plan pins.
	catalog, err := spec.LoadCatalog(specsBase)
	if err != nil {
		return nil, fmt.Errorf("load specs from %s: %w", specsBase, err)
	}
	var pins []spec.Pin
	for _, a := range plan.AllowedIntents {
		pins = append(pins, spec.Pin{Intent: a.Intent, IntentVersion: a.IntentVersion})
	}
	specByIntent, _, err := catalog.SessionSpecs(pins, nil, "0.2")
	if err != nil {
		return nil, err
	}

	// Build defs for allowed intents only
	var defs []toolspec.ToolDef
	for _, allowed := range plan.AllowedIntents {
		s, ok := specByIntent[allowed.Intent]
		if !ok {
			fmt.Fprintf(os.Stderr, "tools-from-lki: warning: allowed intent %q not found in %s\n",
				allowed.Intent, specsBase)
			continue
		}
		defs = append(defs, toolspec.FromSpec(s))
	}
	if len(defs) == 0 {
		return nil, fmt.Errorf("none of the cast plan's allowed_intents were found in %s", specsBase)
	}
	return defs, nil
}

// loadCastPlan reads a cast plan YAML file. Cast plans are always YAML
// (produced by flightplan-compile; see internal/flightplan/emit.go).
func loadCastPlan(path string) (*flightplan.CastPlan, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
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

func emitTools(tools []anthropic.ToolUnionParam, pretty bool) error {
	var data []byte
	var err error
	if pretty {
		data, err = json.MarshalIndent(tools, "", "  ")
	} else {
		data, err = json.Marshal(tools)
	}
	if err != nil {
		return err
	}
	_, err = os.Stdout.Write(append(data, '\n'))
	return err
}

package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/playgroundlogic/lki/internal/quill"
)

// runQuills implements `gauntlet quills` — the quill viewer.
// It reads the cast's JSONL quill log and renders it.
func runQuills(args []string) {
	fs := flag.NewFlagSet("quills", flag.ExitOnError)
	castIDFlag := fs.String("cast", "", "Cast ID to show quills for (required)")
	quillDir := fs.String("quill-dir", ".lki/quills", "Quill log directory")
	jsonFlag := fs.Bool("json", false, "Output raw JSONL (one JSON object per line)")
	verboseFlag := fs.Bool("verbose", false, "Show full Chapter 10 quill detail per stoop")
	verifyFlag := fs.Bool("verify", false, "Verify entry IDs and the hash chain (audit schema 0.3) instead of rendering")

	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: gauntlet quills [flags]\n\n")
		fmt.Fprintf(os.Stderr, "Render the quill log for a cast.\n\n")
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
	if *verifyFlag {
		rep, err := quill.VerifyChain(path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "gauntlet: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("%s: %s (%d entries)", path, rep.Status, rep.Entries)
		if rep.Continues != "" {
			fmt.Printf(", continues %s", rep.Continues)
		}
		if rep.Reason != "" {
			if rep.BrokenAt > 0 {
				fmt.Printf("; line %d", rep.BrokenAt)
			}
			fmt.Printf(": %s", rep.Reason)
		}
		fmt.Println()
		if rep.Status == "broken" || rep.Status == "incomplete" {
			os.Exit(1)
		}
		return
	}
	entries, err := quill.ReadAll(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gauntlet: %v\n", err)
		os.Exit(1)
	}

	if len(entries) == 0 {
		fmt.Fprintf(os.Stderr, "gauntlet: no quill entries for cast/%s\n", *castIDFlag)
		return
	}

	if *jsonFlag {
		// JSON array output for programmatic use
		for _, e := range entries {
			data, _ := json.Marshal(e)
			fmt.Println(string(data))
		}
		return
	}

	// Human-readable rendering
	renderQuills(entries, *castIDFlag, *verboseFlag)
}

// renderQuills renders all quill entries to stdout.
func renderQuills(entries []*quill.Entry, castID string, verbose bool) {
	var stoops []*quill.Entry
	var summary *quill.Entry

	for _, e := range entries {
		if e.EntryType == "cast_summary" {
			summary = e
		} else {
			stoops = append(stoops, e)
		}
	}

	fmt.Printf("cast/%s\n", castID)
	fmt.Printf("%s\n", strings.Repeat("─", 70))

	for _, e := range stoops {
		fmt.Println(quill.SummaryLine(e))
		if verbose {
			renderVerbose(e)
		}
	}

	if summary != nil {
		fmt.Printf("%s\n", strings.Repeat("─", 70))
		renderSummary(summary)
	}
}

// renderSummary prints the cast-level summary block.
func renderSummary(e *quill.Entry) {
	s := e.CastSummary
	if s == nil {
		return
	}

	fmt.Printf("recall    %s\n", s.RecallReason)
	fmt.Printf("stoops    %d total  (%d allowed, %d thwarted)\n",
		s.TotalStoops, s.AllowedStoops, s.ThwartedStoops)
	fmt.Printf("duration  %dms\n", s.DurationMS)

	if s.ThwartedStoops > 0 {
		fmt.Println()
		fmt.Println("  ⚡ Cast had thwarted stoops — see individual entries for determining policies.")
	}
	if s.RecallReason == "agent_complete" {
		fmt.Println()
		fmt.Println("  ✓ Agent completed the cast normally.")
	}
}

// renderVerbose prints the full Chapter 10 quill fields for a stoop.
func renderVerbose(e *quill.Entry) {
	indent := "  "

	// Identity
	fmt.Printf("%sentryID:   %s\n", indent, e.EntryID)
	fmt.Printf("%stimestamp: %s\n", indent, e.Timestamp)
	fmt.Printf("%sintent:    %s@%s\n", indent, e.Intent.Name, e.Intent.Version)
	fmt.Printf("%sprincipal: %s\n", indent, e.Principal.ID)

	// Parameters (show names and types, not values — avoid logging sensitive data)
	if len(e.IntentParameters) > 0 {
		paramKeys := make([]string, 0, len(e.IntentParameters))
		for k := range e.IntentParameters {
			paramKeys = append(paramKeys, k)
		}
		fmt.Printf("%sparams:    %s\n", indent, strings.Join(paramKeys, ", "))
	}

	// Resource bounds
	if len(e.ResourceBounds) > 0 {
		fmt.Printf("%sbounds:    %v\n", indent, e.ResourceBounds)
	}

	// PDP decisions
	if len(e.PDPDecisions) > 0 {
		fmt.Printf("%sPDP decisions:\n", indent)
		for _, d := range e.PDPDecisions {
			outcome := "Allow"
			if d.Decision == "Deny" {
				outcome = "Deny"
			}
			fmt.Printf("%s  [%s] %s  action=%s  resource=%s  (%dms)\n",
				indent, d.CapabilitySource, outcome,
				abbreviate(d.CedarRequest.Action, 40),
				abbreviate(d.CedarRequest.Resource, 40),
				d.EvaluationDurationMS)
			if len(d.DeterminingPolicies) > 0 {
				fmt.Printf("%s      determining: %s\n", indent,
					strings.Join(d.DeterminingPolicies, ", "))
			}
			if d.DeterminingReason != "" {
				fmt.Printf("%s      reason: %s\n", indent, d.DeterminingReason)
			}
		}
	}

	// Resolved capabilities
	if len(e.ResolvedCapabilities) > 0 {
		fmt.Printf("%scapabilities:\n", indent)
		for _, cap := range e.ResolvedCapabilities {
			fmt.Printf("%s  [%s] %s %s\n", indent, cap.Source, cap.ActionName, cap.ResourceID)
		}
	}

	// Execution
	if e.Execution != nil {
		fmt.Printf("%sexecution: %s  %dms\n", indent, e.Execution.Result, e.Execution.DurationMS)
		if e.Execution.Error != nil {
			fmt.Printf("%s  error: %s: %s\n", indent, e.Execution.Error.Type, e.Execution.Error.Message)
		}
	}

	fmt.Println()
}

// abbreviate truncates a string and adds "…" if it exceeds maxLen.
func abbreviate(s string, maxLen int) string {
	// Strip Lki:: prefix for readability
	s = strings.TrimPrefix(s, "Lki::")
	s = strings.TrimPrefix(s, "Action::")

	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen-1] + "…"
}

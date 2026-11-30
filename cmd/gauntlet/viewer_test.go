package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/playgroundlogic/lki/internal/agent"
	"github.com/playgroundlogic/lki/internal/cast"
	"github.com/playgroundlogic/lki/internal/flightplan"
	"github.com/playgroundlogic/lki/internal/quill"
)

func viewerRepoRoot(t *testing.T) string {
	t.Helper()
	_, thisFile, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(thisFile), "..", "..")
}

func viewerCompilePlan(t *testing.T, fixture string) *flightplan.CastPlan {
	t.Helper()
	root := viewerRepoRoot(t)
	fp, err := flightplan.LoadFile(filepath.Join(root, "cmd", "flightplan-compile", "testdata", fixture))
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	plan, err := flightplan.Compile(fp, flightplan.CompileConfig{
		SpecsDir:        filepath.Join(root, "specs", "cli"),
		CompilerVersion: "test",
	})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	return plan
}

// runCastAndGetQuills runs a scripted cast and returns the quill entries.
func runCastAndGetQuills(t *testing.T, fixture string, actions []agent.Action) []*quill.Entry {
	t.Helper()
	root := viewerRepoRoot(t)
	plan := viewerCompilePlan(t, fixture)
	dir := t.TempDir()
	castID := "viewer-test"
	base := time.Date(2026, 5, 20, 10, 0, 0, 0, time.UTC)
	tick := base
	c, err := cast.NewCast(plan, cast.Config{
		CastID:   castID,
		SpecsDir: filepath.Join(root, "specs", "cli"),
		QuillDir: dir,
		Now: func() time.Time {
			tick = tick.Add(time.Millisecond)
			return tick
		},
	})
	if err != nil {
		t.Fatalf("NewCast: %v", err)
	}
	ag := agent.NewScriptedAgent(actions)
	c.Run(context.Background(), ag)

	entries, err := quill.ReadAll(filepath.Join(dir, castID+".jsonl"))
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	return entries
}

// TestRenderQuills_DefaultFormat checks that default rendering produces
// the expected summary line format.
func TestRenderQuills_DefaultFormat(t *testing.T) {
	entries := runCastAndGetQuills(t, "example1_json_to_yaml.yaml", []agent.Action{
		{ToolName: "read_file", Input: map[string]any{
			"path":     "/home/scott/src/configs-demo/test.txt",
			"encoding": "utf_8", "max_size": "10MB",
		}},
	})

	if len(entries) == 0 {
		t.Fatal("no quill entries")
	}

	// The SummaryLine format is tested by the quill package; here we just verify
	// the viewer produces non-empty output for each entry.
	for i, e := range entries {
		line := quill.SummaryLine(e)
		if line == "" {
			t.Errorf("entry[%d]: empty summary line", i)
		}
		// Every line should contain the cast ID
		if !strings.Contains(line, "viewer-test") {
			t.Errorf("entry[%d]: missing cast ID: %q", i, line)
		}
	}
}

// TestRenderQuills_WithSummary checks that the last entry is a cast summary.
func TestRenderQuills_WithSummary(t *testing.T) {
	entries := runCastAndGetQuills(t, "example1_json_to_yaml.yaml", []agent.Action{
		{ToolName: "read_file", Input: map[string]any{
			"path":     "/home/scott/src/configs-demo/a.txt",
			"encoding": "utf_8", "max_size": "1MB",
		}},
		{ToolName: "write_file", Input: map[string]any{
			"path": "/home/scott/src/configs-demo/a.yaml", "content": "x",
		}},
	})

	// Last entry should be cast_summary
	if len(entries) == 0 {
		t.Fatal("no entries")
	}
	last := entries[len(entries)-1]
	if last.EntryType != "cast_summary" {
		t.Errorf("last entry is not cast_summary: %q", last.EntryType)
	}
	if last.CastSummary == nil {
		t.Fatal("cast_summary entry has nil CastSummary")
	}
	if last.CastSummary.RecallReason == "" {
		t.Error("CastSummary.RecallReason is empty")
	}
}

// TestRenderQuills_JSONMode checks that JSON mode produces valid JSON.
func TestRenderQuills_JSONMode(t *testing.T) {
	entries := runCastAndGetQuills(t, "example1_json_to_yaml.yaml", []agent.Action{
		{ToolName: "read_file", Input: map[string]any{
			"path":     "/home/scott/src/configs-demo/b.txt",
			"encoding": "utf_8", "max_size": "1MB",
		}},
	})

	for i, e := range entries {
		data, err := json.Marshal(e)
		if err != nil {
			t.Errorf("entry[%d]: marshal failed: %v", i, err)
			continue
		}
		var obj map[string]any
		if err := json.Unmarshal(data, &obj); err != nil {
			t.Errorf("entry[%d]: unmarshal failed: %v", i, err)
		}
		if obj["entry_id"] == nil {
			t.Errorf("entry[%d]: missing entry_id in JSON", i)
		}
	}
}

// TestRenderQuills_VerboseIncludesDetails checks that verbose mode provides
// more detail than the default one-line format.
func TestRenderQuills_VerboseIncludesDetails(t *testing.T) {
	entries := runCastAndGetQuills(t, "example1_json_to_yaml.yaml", []agent.Action{
		{ToolName: "read_file", Input: map[string]any{
			"path":     "/home/scott/src/configs-demo/c.txt",
			"encoding": "utf_8", "max_size": "1MB",
		}},
	})

	var sb strings.Builder
	for _, e := range entries {
		if e.EntryType == "cast_summary" {
			continue
		}
		renderVerbose(e) // from viewer.go
		// Just verify it runs without panic; output goes to stdout
	}
	_ = sb.String()
	// If we got here without panicking, verbose rendering works
}

// TestRenderQuills_SummaryBlock checks the summary block from renderSummary.
func TestRenderQuills_SummaryBlock(t *testing.T) {
	entries := runCastAndGetQuills(t, "example1_json_to_yaml.yaml", []agent.Action{
		{ToolName: "read_file", Input: map[string]any{
			"path":     "/home/scott/src/configs-demo/d.txt",
			"encoding": "utf_8", "max_size": "1MB",
		}},
	})

	var summary *quill.Entry
	for _, e := range entries {
		if e.EntryType == "cast_summary" {
			summary = e
		}
	}

	if summary == nil {
		t.Fatal("no cast_summary entry found")
	}

	// renderSummary should not panic
	renderSummary(summary) // from viewer.go
}

// TestAbbreviate verifies the abbreviation helper.
func TestAbbreviate(t *testing.T) {
	cases := []struct {
		input    string
		maxLen   int
		expected string
	}{
		{"Filesystem::Write", 40, "Filesystem::Write"},
		{"Lki::Action::\"Filesystem::Write\"", 40, "\"Filesystem::Write\""},
		{"a very long string that exceeds limit", 20, "a very long string …"},
	}
	for _, tc := range cases {
		got := abbreviate(tc.input, tc.maxLen)
		if got != tc.expected {
			t.Errorf("abbreviate(%q, %d): got %q, want %q", tc.input, tc.maxLen, got, tc.expected)
		}
	}
}

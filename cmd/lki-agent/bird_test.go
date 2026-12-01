package main

import (
	"context"
	"github.com/playgroundlogic/lki/gauntlet"
	"path/filepath"
	"slices"
	"testing"

	"github.com/playgroundlogic/lki/internal/quill"
)

// Tests for #44: the agent runs the plan's bird, and the quill records
// both the declared bird and the model that ran.

func runOneRead(t *testing.T, model string) (*FakeLLM, []*quill.Entry, string) {
	t.Helper()
	root := repoRoot(t)
	plan := compilePlan(t, "example1_json_to_yaml.yaml")
	dir := t.TempDir()
	fake := NewFakeLLM([]LLMResponse{
		{StopReason: "tool_use", Blocks: []LLMContent{
			toolUse("tu1", "read_file", map[string]any{
				"path": "/home/scott/src/configs-demo/configs/db.json", "encoding": "utf_8", "max_size": "10MB",
			}),
		}},
	})
	if _, err := RunCast(context.Background(), gauntlet.PlanFromCompiled(plan), fake, RunConfig{
		CastID: "bird", SpecsDir: filepath.Join(root, "specs", "cli"), QuillDir: dir, Model: model,
		Price: Price{InputPerMTok: 1, OutputPerMTok: 1}, // the override model has no list price
	}); err != nil {
		t.Fatalf("RunCast: %v", err)
	}
	entries, err := quill.ReadAll(filepath.Join(dir, "bird.jsonl"))
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	return fake, entries, plan.Bird
}

func TestModelDefaultsToPlanBird(t *testing.T) {
	fake, entries, bird := runOneRead(t, "")
	if bird == "" {
		t.Fatal("fixture plan has no bird")
	}
	for i, m := range fake.Models {
		if m != bird {
			t.Errorf("request %d used model %q, want the plan's bird %q", i, m, bird)
		}
	}
	for i, e := range entries {
		for _, want := range []string{"bird:" + bird, "model:" + bird} {
			if !slices.Contains(e.Principal.Labels, want) {
				t.Errorf("entry %d labels %v missing %q", i, e.Principal.Labels, want)
			}
		}
	}
}

func TestModelOverrideRecordsBirdAndModel(t *testing.T) {
	const override = "claude-override-test"
	fake, entries, bird := runOneRead(t, override)
	if len(fake.Models) == 0 || fake.Models[0] != override {
		t.Fatalf("models sent: %v, want %q", fake.Models, override)
	}
	for i, e := range entries {
		if !slices.Contains(e.Principal.Labels, "bird:"+bird) || !slices.Contains(e.Principal.Labels, "model:"+override) {
			t.Errorf("entry %d labels %v, want bird:%s and model:%s", i, e.Principal.Labels, bird, override)
		}
	}
}

func TestRunCastRequiresBirdOrModel(t *testing.T) {
	plan := compilePlan(t, "example1_json_to_yaml.yaml")
	plan.Bird = ""
	_, err := RunCast(context.Background(), gauntlet.PlanFromCompiled(plan), NewFakeLLM(nil), RunConfig{
		SpecsDir: filepath.Join(repoRoot(t), "specs", "cli"), QuillDir: t.TempDir(),
	})
	if err == nil {
		t.Fatal("expected an error when neither the plan's bird nor --model is set")
	}
}

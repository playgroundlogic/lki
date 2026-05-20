package flightplan_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/playgroundlogic/lki/internal/flightplan"
)

func compileExample(t *testing.T, fixtureName string) *flightplan.CastPlan {
	t.Helper()
	fp, err := flightplan.LoadFile(filepath.Join(testdataDir(t), fixtureName))
	if err != nil {
		t.Fatalf("LoadFile(%s): %v", fixtureName, err)
	}
	_, thisFile, _, _ := runtimeCallerHelper()
	root := filepath.Join(filepath.Dir(thisFile), "..", "..")
	specsDir := filepath.Join(root, "specs", "cli")

	plan, err := flightplan.Compile(fp, flightplan.CompileConfig{
		SpecsDir:        specsDir,
		CompilerVersion: "test",
	})
	if err != nil {
		t.Fatalf("Compile(%s): %v", fixtureName, err)
	}
	return plan
}

func TestCompileExample1_JSONToYAML(t *testing.T) {
	plan := compileExample(t, "example1_json_to_yaml.yaml")

	// Cast plan identity
	if plan.CastPlanVersion != "0.1" {
		t.Errorf("CastPlanVersion: got %q", plan.CastPlanVersion)
	}
	if plan.Bird != "claude-sonnet-4-5" {
		t.Errorf("Bird: got %q", plan.Bird)
	}

	// Included intents (workspace + git, no network)
	assertIntentAllowed(t, plan, "read_file")
	assertIntentAllowed(t, plan, "write_file")
	assertIntentAllowed(t, plan, "grep_files")
	assertIntentAllowed(t, plan, "list_directory")
	assertIntentAllowed(t, plan, "remove_files")
	assertIntentAllowed(t, plan, "commit_changes")

	// Omitted: no network scope
	assertIntentOmitted(t, plan, "fetch_url")

	// Cedar policies
	if plan.CedarPolicies.SafetyFloor == "" {
		t.Error("SafetyFloor is empty; should always be non-empty")
	}
	if len(plan.CedarPolicies.Baselines) == 0 {
		t.Error("Baselines map is empty")
	}
	if plan.CedarPolicies.TenantTemplate == "" {
		t.Error("TenantTemplate is empty")
	}

	// Tenant template should restrict to workspace
	if !strings.Contains(plan.CedarPolicies.TenantTemplate, "is_within_working_dir") {
		t.Error("TenantTemplate missing workspace restriction")
	}
	// And git branch restriction
	if !strings.Contains(plan.CedarPolicies.TenantTemplate, "main") {
		t.Error("TenantTemplate missing git branch restriction for 'main'")
	}

	// Runtime
	if plan.Runtime.TimeoutMS != 10*60*1000 { // 10m
		t.Errorf("Runtime.TimeoutMS: got %d, want %d", plan.Runtime.TimeoutMS, 10*60*1000)
	}
	if plan.Runtime.StoopLimit != 50 {
		t.Errorf("Runtime.StoopLimit: got %d, want 50", plan.Runtime.StoopLimit)
	}
	if plan.Runtime.CostLimitResource != "cents" {
		t.Errorf("Runtime.CostLimitResource: got %q, want cents (50¢)", plan.Runtime.CostLimitResource)
	}
	if plan.Runtime.CostLimitUnits != 50 {
		t.Errorf("Runtime.CostLimitUnits: got %d, want 50 (50¢)", plan.Runtime.CostLimitUnits)
	}

	// Recall
	if !plan.Recall.AbortOnBudgetExhausted {
		t.Error("Recall.AbortOnBudgetExhausted: expected true")
	}
	if !plan.Recall.AbortOnTimeout {
		t.Error("Recall.AbortOnTimeout: expected true")
	}
	if plan.Recall.AbortOnThwartedStoop != "any" {
		t.Errorf("Recall.AbortOnThwartedStoop: got %v, want any", plan.Recall.AbortOnThwartedStoop)
	}

	// Success criteria passthrough
	if len(plan.SuccessCriteria) != 3 {
		t.Errorf("SuccessCriteria: got %d items, want 3", len(plan.SuccessCriteria))
	}

	// Provenance
	if plan.CompiledFrom.CompilerVersion != "test" {
		t.Errorf("CompiledFrom.CompilerVersion: got %q", plan.CompiledFrom.CompilerVersion)
	}
	if plan.CompiledFrom.FlightPlanSHA256 == "" {
		t.Error("CompiledFrom.FlightPlanSHA256 is empty")
	}
	if plan.CompiledFrom.CompiledAt == "" {
		t.Error("CompiledFrom.CompiledAt is empty")
	}
}

func TestCompileExample2_ReadOnly(t *testing.T) {
	plan := compileExample(t, "example2_readonly.yaml")

	// Workspace grants all fs operations per format draft (F-046)
	assertIntentAllowed(t, plan, "read_file")
	assertIntentAllowed(t, plan, "grep_files")
	assertIntentAllowed(t, plan, "list_directory")
	assertIntentAllowed(t, plan, "write_file")
	assertIntentAllowed(t, plan, "remove_files")

	// No git scope → commit_changes omitted
	assertIntentOmitted(t, plan, "commit_changes")
	// No network → fetch_url omitted
	assertIntentOmitted(t, plan, "fetch_url")

	// Metadata passthrough
	if plan.Metadata == nil {
		t.Fatal("Metadata is nil")
	}
	if plan.Metadata.Ticket != "BACK-1842" {
		t.Errorf("Metadata.Ticket: got %q", plan.Metadata.Ticket)
	}

	// 20m duration → 1200000ms
	if plan.Runtime.TimeoutMS != 20*60*1000 {
		t.Errorf("Runtime.TimeoutMS: got %d, want %d", plan.Runtime.TimeoutMS, 20*60*1000)
	}
	// Default stoop limit (stoops not declared in example2)
	if plan.Runtime.StoopLimit != 200 {
		t.Errorf("Runtime.StoopLimit: got %d, want 200", plan.Runtime.StoopLimit)
	}
}

func TestCompileExample3_Network(t *testing.T) {
	plan := compileExample(t, "example3_network.yaml")

	// fetch_url should be included (network permitted)
	assertIntentAllowed(t, plan, "fetch_url")
	assertIntentAllowed(t, plan, "read_file")
	assertIntentAllowed(t, plan, "write_file")

	// No git scope → commit_changes omitted
	assertIntentOmitted(t, plan, "commit_changes")

	// Tenant template should include network restriction to api.example.com
	if !strings.Contains(plan.CedarPolicies.TenantTemplate, "api.example.com") {
		t.Error("TenantTemplate missing network permit for api.example.com")
	}

	// 15m duration → 900000ms
	if plan.Runtime.TimeoutMS != 15*60*1000 {
		t.Errorf("Runtime.TimeoutMS: got %d, want %d", plan.Runtime.TimeoutMS, 15*60*1000)
	}
}

func TestCompileEmitYAML(t *testing.T) {
	plan := compileExample(t, "example1_json_to_yaml.yaml")
	data, err := flightplan.EmitCastPlan(plan, flightplan.EmitYAML)
	if err != nil {
		t.Fatalf("EmitCastPlan(YAML): %v", err)
	}
	if len(data) == 0 {
		t.Error("EmitCastPlan returned empty bytes")
	}
	// Must contain key fields
	text := string(data)
	for _, expected := range []string{"cast_plan_version:", "quarry:", "cedar_policies:", "runtime:", "recall:"} {
		if !strings.Contains(text, expected) {
			t.Errorf("YAML output missing %q", expected)
		}
	}
}

func TestCompileEmitJSON(t *testing.T) {
	plan := compileExample(t, "example1_json_to_yaml.yaml")
	data, err := flightplan.EmitCastPlan(plan, flightplan.EmitJSON)
	if err != nil {
		t.Fatalf("EmitCastPlan(JSON): %v", err)
	}
	if len(data) == 0 {
		t.Error("EmitCastPlan returned empty bytes")
	}
	text := string(data)
	if !strings.Contains(text, `"cast_plan_version"`) {
		t.Error("JSON output missing cast_plan_version")
	}
}

func TestCompileDeterministic(t *testing.T) {
	// Two compilations of the same flight plan should produce identical
	// cast plans (modulo compiled_at timestamp and SHA256).
	fp, err := flightplan.LoadFile(filepath.Join(testdataDir(t), "example1_json_to_yaml.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	_, thisFile, _, _ := runtimeCallerHelper()
	root := filepath.Join(filepath.Dir(thisFile), "..", "..")
	specsDir := filepath.Join(root, "specs", "cli")
	cfg := flightplan.CompileConfig{SpecsDir: specsDir, CompilerVersion: "test"}

	p1, err := flightplan.Compile(fp, cfg)
	if err != nil {
		t.Fatal(err)
	}
	p2, err := flightplan.Compile(fp, cfg)
	if err != nil {
		t.Fatal(err)
	}

	// Baselines, safety floor, tenant template must be identical
	if p1.CedarPolicies.SafetyFloor != p2.CedarPolicies.SafetyFloor {
		t.Error("SafetyFloor not deterministic")
	}
	if p1.CedarPolicies.TenantTemplate != p2.CedarPolicies.TenantTemplate {
		t.Error("TenantTemplate not deterministic")
	}
	for intent, baseline := range p1.CedarPolicies.Baselines {
		if p2.CedarPolicies.Baselines[intent] != baseline {
			t.Errorf("Baseline[%s] not deterministic", intent)
		}
	}

	// Allowed/omitted intent lists must be identical
	if len(p1.AllowedIntents) != len(p2.AllowedIntents) {
		t.Errorf("AllowedIntents length: %d vs %d", len(p1.AllowedIntents), len(p2.AllowedIntents))
	}
	for i := range p1.AllowedIntents {
		if p1.AllowedIntents[i].Intent != p2.AllowedIntents[i].Intent {
			t.Errorf("AllowedIntents[%d] not deterministic: %q vs %q",
				i, p1.AllowedIntents[i].Intent, p2.AllowedIntents[i].Intent)
		}
	}
}

// ── Helpers ──────────────────────────────────────────────────────────────────

func assertIntentAllowed(t *testing.T, plan *flightplan.CastPlan, intent string) {
	t.Helper()
	for _, r := range plan.AllowedIntents {
		if r.Intent == intent {
			return
		}
	}
	// Also check it's not in baselines
	t.Errorf("intent %q not in AllowedIntents (got: %v)", intent, intentNames(plan.AllowedIntents))
}

func assertIntentOmitted(t *testing.T, plan *flightplan.CastPlan, intent string) {
	t.Helper()
	for _, r := range plan.OmittedIntents {
		if r.Intent == intent {
			return
		}
	}
	t.Errorf("intent %q not in OmittedIntents (got allowed: %v)", intent, intentNames(plan.AllowedIntents))
}

func intentNames(records []flightplan.IntentRecord) []string {
	names := make([]string, len(records))
	for i, r := range records {
		names[i] = r.Intent
	}
	return names
}

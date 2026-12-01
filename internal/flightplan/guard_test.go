package flightplan_test

import (
	"path/filepath"
	"testing"

	"github.com/playgroundlogic/lki/internal/flightplan"
)

// Tests for #56: guard plans.

func TestCompileGuardPlan(t *testing.T) {
	fp, err := flightplan.LoadFile(filepath.Join(testdataDir(t), "guard_workspace.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := flightplan.Compile(fp, flightplan.CompileConfig{SpecsDir: specsDir(t), CompilerVersion: "test", Guard: true})
	if err != nil {
		t.Fatalf("Compile --guard: %v", err)
	}
	if !plan.IsGuard() || plan.Quarry != "" {
		t.Errorf("mode=%q quarry=%q, want a guard plan with no quarry", plan.Mode, plan.Quarry)
	}
	if plan.Runtime != (flightplan.RuntimeSpec{}) {
		t.Errorf("guard plan has runtime limits: %+v", plan.Runtime)
	}
	if plan.Recall.AbortOnBudgetExhausted || plan.Recall.AbortOnTimeout || plan.Recall.AbortOnExplicitRecall || plan.Recall.AbortOnThwartedStoop != false {
		t.Errorf("guard plan has recall: %+v", plan.Recall)
	}
	assertIntentAllowed(t, plan, "read_file")
	assertIntentAllowed(t, plan, "write_file")
	assertIntentOmitted(t, plan, "fetch_url")
	if plan.CedarPolicies.SafetyFloor == "" || plan.CedarPolicies.TenantTemplate == "" {
		t.Error("guard plan lacks the safety floor or tenant template")
	}

	// The same file is not a cast.
	if _, err := flightplan.Compile(fp, flightplan.CompileConfig{SpecsDir: specsDir(t), CompilerVersion: "test"}); err == nil {
		t.Error("compiling a guard plan as a cast should fail (no quarry)")
	}
}

func TestValidateGuard_RejectsCastFields(t *testing.T) {
	fp, err := flightplan.LoadFile(filepath.Join(testdataDir(t), "example1_json_to_yaml.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	err = flightplan.ValidateGuard(fp)
	requireIssue(t, err, fail, "quarry", "a guard plan has no quarry")
	requireIssue(t, err, fail, "budget", "a guard plan has no budget")
	requireIssue(t, err, fail, "recall", "a guard plan has no recall")
}

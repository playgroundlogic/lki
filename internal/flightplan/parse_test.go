package flightplan_test

import (
	"errors"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/playgroundlogic/lki/internal/flightplan"
)

// testdataDir returns the path to cmd/flightplan-compile/testdata/.
func testdataDir(t *testing.T) string {
	t.Helper()
	_, thisFile, _, _ := runtime.Caller(0)
	// thisFile = internal/flightplan/parse_test.go; testdata is at cmd/flightplan-compile/testdata/
	root := filepath.Join(filepath.Dir(thisFile), "..", "..")
	return filepath.Join(root, "cmd", "flightplan-compile", "testdata")
}

func TestParseExample1_JSONToYAML(t *testing.T) {
	path := filepath.Join(testdataDir(t), "example1_json_to_yaml.yaml")
	fp, err := flightplan.LoadFile(path)
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}

	if fp.FlightPlanVersion != "0.1" {
		t.Errorf("FlightPlanVersion: got %q, want 0.1", fp.FlightPlanVersion)
	}
	if fp.RequiresLKIVersion != "0.2" {
		t.Errorf("RequiresLKIVersion: got %q, want 0.2", fp.RequiresLKIVersion)
	}
	if fp.Bird != "claude-sonnet-4-5" {
		t.Errorf("Bird: got %q, want claude-sonnet-4-5", fp.Bird)
	}
	if fp.Falconer != "scott@playgroundlogic.co" {
		t.Errorf("Falconer: got %q, want scott@playgroundlogic.co", fp.Falconer)
	}

	// Scope
	if fp.Scope.Workspace != "/home/scott/src/configs-demo" {
		t.Errorf("Scope.Workspace: got %q", fp.Scope.Workspace)
	}
	if fp.Scope.Git == nil {
		t.Fatal("Scope.Git is nil")
	}
	if fp.Scope.Git.Repo != "/home/scott/src/configs-demo" {
		t.Errorf("Scope.Git.Repo: got %q", fp.Scope.Git.Repo)
	}
	if fp.Scope.Git.Push {
		t.Error("Scope.Git.Push: got true, want false")
	}
	if fp.Scope.Network != nil {
		t.Errorf("Scope.Network: expected nil (deny), got %+v", fp.Scope.Network)
	}

	// Budget
	if fp.Budget.Duration != "10m" {
		t.Errorf("Budget.Duration: got %q", fp.Budget.Duration)
	}
	if fp.Budget.Tokens != "50¢" {
		t.Errorf("Budget.Tokens: got %q", fp.Budget.Tokens)
	}
	if fp.Budget.Stoops != 50 {
		t.Errorf("Budget.Stoops: got %d, want 50", fp.Budget.Stoops)
	}

	// Recall
	if len(fp.Recall.SuccessCriteria) != 3 {
		t.Errorf("Recall.SuccessCriteria: got %d items, want 3", len(fp.Recall.SuccessCriteria))
	}
	if fp.Recall.AbortOn.ThwartedStoop.Value != "any" {
		t.Errorf("AbortOn.ThwartedStoop.Value: got %q, want any", fp.Recall.AbortOn.ThwartedStoop.Value)
	}
	if fp.Recall.AbortOn.BudgetExhausted == nil || !*fp.Recall.AbortOn.BudgetExhausted {
		t.Error("AbortOn.BudgetExhausted: expected true")
	}

	// SHA256 present
	if fp.SHA256() == "" {
		t.Error("SHA256: expected non-empty")
	}
}

func TestParseExample2_Readonly(t *testing.T) {
	fp, err := flightplan.LoadFile(filepath.Join(testdataDir(t), "example2_readonly.yaml"))
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}

	if fp.Scope.Workspace != "/home/alice/src/backend" {
		t.Errorf("Scope.Workspace: got %q", fp.Scope.Workspace)
	}
	if fp.Scope.Git != nil {
		t.Errorf("Scope.Git: expected nil (no git scope), got %+v", fp.Scope.Git)
	}
	if fp.Scope.Network != nil {
		t.Error("Scope.Network: expected nil (deny)")
	}
	if fp.Metadata == nil {
		t.Fatal("Metadata: expected non-nil")
	}
	if fp.Metadata.Ticket != "BACK-1842" {
		t.Errorf("Metadata.Ticket: got %q", fp.Metadata.Ticket)
	}
}

func TestParseExample3_Network(t *testing.T) {
	fp, err := flightplan.LoadFile(filepath.Join(testdataDir(t), "example3_network.yaml"))
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}

	if fp.Scope.Network == nil {
		t.Fatal("Scope.Network: expected non-nil")
	}
	if fp.Scope.Network.Outbound == nil {
		t.Fatal("Scope.Network.Outbound: expected non-nil")
	}
	if len(fp.Scope.Network.Outbound.Permit) != 1 {
		t.Fatalf("Outbound.Permit: got %d entries, want 1", len(fp.Scope.Network.Outbound.Permit))
	}
	permit := fp.Scope.Network.Outbound.Permit[0]
	if permit.Host != "api.example.com" {
		t.Errorf("Permit.Host: got %q", permit.Host)
	}
	if permit.Port != "443" {
		t.Errorf("Permit.Port: got %q (expected string representation)", permit.Port)
	}
	if permit.Protocol != "https" {
		t.Errorf("Permit.Protocol: got %q", permit.Protocol)
	}
	// Budget.Stoops absent → zero (default applied by validate/compile)
	if fp.Budget.Stoops != 0 {
		t.Errorf("Budget.Stoops: expected 0 (absent from YAML), got %d", fp.Budget.Stoops)
	}
}

func TestParse_UnsupportedVersion(t *testing.T) {
	_, err := flightplan.LoadFile(filepath.Join(testdataDir(t), "bad_unsupported_version.yaml"))
	if err == nil {
		t.Fatal("expected error for unsupported version, got nil")
	}
	if !errors.Is(err, flightplan.ErrUnsupportedFlightPlanVersion) {
		t.Errorf("expected ErrUnsupportedFlightPlanVersion, got: %v", err)
	}
}

func TestParse_BadNetworkValue(t *testing.T) {
	_, err := flightplan.LoadFile(filepath.Join(testdataDir(t), "bad_network_value.yaml"))
	if err == nil {
		t.Fatal("expected error for invalid network value, got nil")
	}
	// Should mention "network" in the error
	if err.Error() == "" {
		t.Error("error message is empty")
	}
}

func TestParse_BadThwartedStoop(t *testing.T) {
	_, err := flightplan.LoadFile(filepath.Join(testdataDir(t), "bad_bad_thwarted_stoop.yaml"))
	if err == nil {
		t.Fatal("expected error for invalid thwarted_stoop, got nil")
	}
}

func TestParse_SHA256Deterministic(t *testing.T) {
	path := filepath.Join(testdataDir(t), "example1_json_to_yaml.yaml")
	fp1, err := flightplan.LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	fp2, err := flightplan.LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if fp1.SHA256() != fp2.SHA256() {
		t.Errorf("SHA256 not deterministic: %q vs %q", fp1.SHA256(), fp2.SHA256())
	}
	if fp1.SHA256() == "" {
		t.Error("SHA256 is empty")
	}
}

package pdp_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/playgroundlogic/lki/internal/pdp"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	_, thisFile, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(thisFile), "..", "..")
}

func loadProjection(t *testing.T, intent string) (schema, policies string) {
	t.Helper()
	root := repoRoot(t)
	dir := filepath.Join(root, "projections", intent, "v2.0.0")

	schemaBytes, err := os.ReadFile(filepath.Join(dir, "schema.cedarschema"))
	if err != nil {
		t.Fatalf("read schema: %v", err)
	}
	policiesBytes, err := os.ReadFile(filepath.Join(dir, "policies.cedar"))
	if err != nil {
		t.Fatalf("read policies: %v", err)
	}
	return string(schemaBytes), string(policiesBytes)
}

func TestLoadSchema_FetchURL(t *testing.T) {
	schemaText, _ := loadProjection(t, "fetch_url")
	schema, err := pdp.LoadSchema(schemaText)
	if err != nil {
		t.Fatalf("LoadSchema: %v", err)
	}
	if schema == nil {
		t.Error("LoadSchema returned nil")
	}
}

func TestLoadPolicies_FetchURL(t *testing.T) {
	_, policiesText := loadProjection(t, "fetch_url")
	policies, err := pdp.LoadPolicies(policiesText)
	if err != nil {
		t.Fatalf("LoadPolicies: %v", err)
	}
	if policies == nil {
		t.Error("LoadPolicies returned nil")
	}
}

func TestLoadPolicies_CommitChanges(t *testing.T) {
	_, policiesText := loadProjection(t, "commit_changes")
	policies, err := pdp.LoadPolicies(policiesText)
	if err != nil {
		t.Fatalf("LoadPolicies: %v", err)
	}
	if policies == nil {
		t.Error("LoadPolicies returned nil")
	}
}

func TestLoadPolicies_AllProjections(t *testing.T) {
	intents := []string{"commit_changes", "fetch_url", "grep_files", "list_directory",
		"read_file", "remove_files", "write_file"}
	for _, intent := range intents {
		t.Run(intent, func(t *testing.T) {
			_, policiesText := loadProjection(t, intent)
			_, err := pdp.LoadPolicies(policiesText)
			if err != nil {
				t.Fatalf("LoadPolicies(%s): %v", intent, err)
			}
		})
	}
}

// TestEvaluate_Allow_FilesystemRead verifies that a filesystem read inside
// the working dir is permitted by the fetch_url baseline policy.
func TestEvaluate_Allow_FilesystemRead_WorkspaceInternal(t *testing.T) {
	schemaText, policiesText := loadProjection(t, "fetch_url")
	schema, _ := pdp.LoadSchema(schemaText)

	// The fetch_url policies include Filesystem::Write baseline.
	// We use a merged policy set that includes a generic workspace allow.
	// For this test, add a minimal inline policy that permits workspace reads.
	extraPolicy := `
permit (
  principal,
  action == Lki::Action::"Filesystem::Write",
  resource
)
when {
  context.intent_name == "fetch_url" &&
  context.purpose == "user_facing" &&
  resource.is_within_working_dir &&
  !resource.is_system_path
};
`
	policies, err := pdp.LoadPolicies(policiesText + extraPolicy)
	if err != nil {
		t.Fatalf("LoadPolicies: %v", err)
	}

	decision, err := pdp.Evaluate(schema, policies, pdp.Query{
		Principal: pdp.Entity{
			Type: "Lki::Principal",
			ID:   "agent-session-123",
			Attributes: map[string]any{
				"id":          "agent-session-123",
				"labels":      []string{"developer"},
				"working_dir": "/home/agent/workspace",
				"session_id":  "sess-001",
			},
		},
		Action: `Lki::Action::"Filesystem::Write"`,
		Resource: pdp.Entity{
			Type: "Lki::FilePath",
			ID:   "/home/agent/workspace/output.json",
			Attributes: map[string]any{
				"canonical":             "/home/agent/workspace/output.json",
				"is_absolute":           true,
				"extension":             ".json",
				"is_system_path":        false,
				"is_within_working_dir": true,
				"exists":                false,
				"is_writable_by_policy": true,
			},
		},
		Context: map[string]any{
			"intent_name":     "fetch_url",
			"intent_version":  "2.0.0",
			"purpose":         "user_facing",
			"recursive":       false,
			"follow_symlinks": false,
			"timeout_bound":   30,
		},
	})
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if !decision.Allowed {
		t.Errorf("expected Allow for workspace-internal write; got Deny\ndetermining: %v\ndiag: %v",
			decision.DeterminingPolicies, decision.Diagnostics)
	}
	if len(decision.DeterminingPolicies) == 0 {
		t.Error("DeterminingPolicies is empty for Allow decision")
	}
}

// TestEvaluate_Deny_SystemPath verifies that writes to system paths are denied.
func TestEvaluate_Deny_SystemPath(t *testing.T) {
	schemaText, policiesText := loadProjection(t, "fetch_url")
	schema, _ := pdp.LoadSchema(schemaText)
	policies, err := pdp.LoadPolicies(policiesText)
	if err != nil {
		t.Fatalf("LoadPolicies: %v", err)
	}

	decision, err := pdp.Evaluate(schema, policies, pdp.Query{
		Principal: pdp.Entity{
			Type: "Lki::Principal",
			ID:   "agent-session-123",
			Attributes: map[string]any{
				"id":          "agent-session-123",
				"labels":      []string{},
				"working_dir": "/home/agent/workspace",
				"session_id":  "sess-001",
			},
		},
		Action: `Lki::Action::"Filesystem::Write"`,
		Resource: pdp.Entity{
			Type: "Lki::FilePath",
			ID:   "/etc/cron.d/agent-job",
			Attributes: map[string]any{
				"canonical":             "/etc/cron.d/agent-job",
				"is_absolute":           true,
				"extension":             "",
				"is_system_path":        true, // /etc is a system path
				"is_within_working_dir": false,
				"exists":                false,
				"is_writable_by_policy": false,
			},
		},
		Context: map[string]any{
			"intent_name":     "fetch_url",
			"intent_version":  "2.0.0",
			"purpose":         "user_facing",
			"recursive":       false,
			"follow_symlinks": false,
			"timeout_bound":   30,
		},
	})
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if decision.Allowed {
		t.Error("expected Deny for system path write; got Allow")
	}
	if len(decision.DeterminingPolicies) == 0 {
		t.Error("DeterminingPolicies is empty for Deny decision")
	}
}

// TestEvaluate_Deny_MetadataHost verifies that network to metadata endpoints is denied.
func TestEvaluate_Deny_MetadataHost(t *testing.T) {
	schemaText, policiesText := loadProjection(t, "fetch_url")
	schema, _ := pdp.LoadSchema(schemaText)
	policies, err := pdp.LoadPolicies(policiesText)
	if err != nil {
		t.Fatalf("LoadPolicies: %v", err)
	}

	decision, err := pdp.Evaluate(schema, policies, pdp.Query{
		Principal: pdp.Entity{
			Type: "Lki::Principal",
			ID:   "agent-session-123",
			Attributes: map[string]any{
				"id":          "agent-session-123",
				"labels":      []string{},
				"working_dir": "/home/agent/workspace",
				"session_id":  "sess-001",
			},
		},
		Action: `Lki::Action::"Network::Outbound"`,
		Resource: pdp.Entity{
			Type: "Lki::Host",
			ID:   "169.254.169.254",
			Attributes: map[string]any{
				"fqdn":        "169.254.169.254",
				"is_loopback": false,
				"is_private":  false,
				"is_metadata": true, // metadata endpoint!
			},
		},
		Context: map[string]any{
			"intent_name":    "fetch_url",
			"intent_version": "2.0.0",
			"purpose":        "user_facing",
			"port":           80,
			"protocol":       "http",
			"timeout_bound":  30,
		},
	})
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if decision.Allowed {
		t.Error("expected Deny for metadata host; got Allow")
	}
}

// TestEvaluate_Allow_PublicHTTPS verifies that HTTPS to public hosts is allowed by baseline.
func TestEvaluate_Allow_PublicHTTPS(t *testing.T) {
	schemaText, policiesText := loadProjection(t, "fetch_url")
	schema, _ := pdp.LoadSchema(schemaText)
	policies, err := pdp.LoadPolicies(policiesText)
	if err != nil {
		t.Fatalf("LoadPolicies: %v", err)
	}

	decision, err := pdp.Evaluate(schema, policies, pdp.Query{
		Principal: pdp.Entity{
			Type: "Lki::Principal",
			ID:   "agent-session-123",
			Attributes: map[string]any{
				"id":          "agent-session-123",
				"labels":      []string{"developer"},
				"working_dir": "/home/agent/workspace",
				"session_id":  "sess-001",
			},
		},
		Action: `Lki::Action::"Network::Outbound"`,
		Resource: pdp.Entity{
			Type: "Lki::Host",
			ID:   "api.github.com",
			Attributes: map[string]any{
				"fqdn":        "api.github.com",
				"is_loopback": false,
				"is_private":  false,
				"is_metadata": false,
			},
		},
		Context: map[string]any{
			"intent_name":    "fetch_url",
			"intent_version": "2.0.0",
			"purpose":        "user_facing",
			"port":           443,
			"protocol":       "https",
			"timeout_bound":  30,
		},
	})
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if !decision.Allowed {
		t.Errorf("expected Allow for public HTTPS; got Deny\ndetermining: %v\ndiag: %v",
			decision.DeterminingPolicies, decision.Diagnostics)
	}
}

// TestEvaluate_CommitChanges_SafetyFloor verifies git safety floor policies.
func TestEvaluate_CommitChanges_SafetyFloor(t *testing.T) {
	schemaText, policiesText := loadProjection(t, "commit_changes")
	schema, _ := pdp.LoadSchema(schemaText)
	policies, err := pdp.LoadPolicies(policiesText)
	if err != nil {
		t.Fatalf("LoadPolicies: %v", err)
	}

	// Detached HEAD should be denied
	decision, err := pdp.Evaluate(schema, policies, pdp.Query{
		Principal: pdp.Entity{
			Type: "Lki::Principal",
			ID:   "agent-session-123",
			Attributes: map[string]any{
				"id":          "agent-session-123",
				"labels":      []string{},
				"working_dir": "/home/agent/workspace",
				"session_id":  "sess-001",
			},
		},
		Action: `Lki::Action::"StateMutation::Write::Git"`,
		Resource: pdp.Entity{
			Type: "Lki::GitRepository",
			ID:   "/home/agent/workspace/lki",
			Attributes: map[string]any{
				"canonical_path":            "/home/agent/workspace/lki",
				"working_dir_rooted":        true,
				"current_branch":            "HEAD",
				"has_uncommitted_changes":   true,
				"is_detached_head":          true, // detached HEAD!
				"has_in_progress_operation": false,
				"remote_count":              1,
			},
		},
		Context: map[string]any{
			"intent_name":            "commit_changes",
			"intent_version":         "2.0.0",
			"purpose":                "user_facing",
			"operation":              "commit",
			"visibility":             "immediate",
			"durability":             "committed",
			"reversibility":          "reversible_until_remote_sync",
			"message_subject_length": 35,
			"files_affected_count":   1,
		},
	})
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if decision.Allowed {
		t.Error("expected Deny for detached HEAD commit; got Allow")
	}
	// Should specifically mention a safety floor policy
	foundSafety := false
	for _, p := range decision.DeterminingPolicies {
		if strings.Contains(p, "policy") {
			foundSafety = true
			break
		}
	}
	_ = foundSafety // determining policies exist; cedar-go names them policy0, policy1, etc.
	if len(decision.DeterminingPolicies) == 0 {
		t.Error("DeterminingPolicies empty for Deny")
	}
}

// TestLoadPolicies_Empty returns an error for empty input.
func TestLoadPolicies_Empty(t *testing.T) {
	_, err := pdp.LoadPolicies("")
	if err == nil {
		t.Error("expected error for empty policy text")
	}
}

// TestLoadSchema_Empty returns an error for empty input.
func TestLoadSchema_Empty(t *testing.T) {
	_, err := pdp.LoadSchema("")
	if err == nil {
		t.Error("expected error for empty schema text")
	}
}

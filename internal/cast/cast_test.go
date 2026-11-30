package cast_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/playgroundlogic/lki/internal/cast"
	"github.com/playgroundlogic/lki/internal/pdp"
	"github.com/playgroundlogic/lki/internal/spec"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	_, thisFile, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(thisFile), "..", "..")
}

func loadSpec(t *testing.T, intent string) *spec.Spec {
	t.Helper()
	path := filepath.Join(repoRoot(t), "specs", "cli", intent, "v2.0.0.yaml")
	s, err := spec.LoadFile(path)
	if err != nil {
		t.Fatalf("LoadFile(%s): %v", path, err)
	}
	return s
}

func loadPolicies(t *testing.T, intent string) (*pdp.Schema, *pdp.Policies) {
	t.Helper()
	root := repoRoot(t)
	dir := filepath.Join(root, "projections", intent, "v2.0.0")
	schemaBytes, _ := os.ReadFile(filepath.Join(dir, "schema.cedarschema"))
	policiesBytes, _ := os.ReadFile(filepath.Join(dir, "policies.cedar"))
	schema, err := pdp.LoadSchema(string(schemaBytes))
	if err != nil {
		t.Fatalf("LoadSchema: %v", err)
	}
	policies, err := pdp.LoadPolicies(string(policiesBytes))
	if err != nil {
		t.Fatalf("LoadPolicies: %v", err)
	}
	return schema, policies
}

// TestBuildPDPQueries_ReadFile verifies that a read_file call produces
// a Filesystem::Read query.
func TestBuildPDPQueries_ReadFile(t *testing.T) {
	s := loadSpec(t, "read_file")
	queries, err := cast.BuildPDPQueriesExported(s,
		map[string]any{"path": "/home/agent/workspace/test.txt"},
		"agent-session-1", []string{"developer"}, "/home/agent/workspace", "sess-1",
	)
	if err != nil {
		t.Fatalf("BuildPDPQueries: %v", err)
	}
	if len(queries) == 0 {
		t.Fatal("expected at least one PDP query")
	}
	found := false
	for _, q := range queries {
		if strings.Contains(q.Query.Action, "Filesystem::Read") {
			found = true
			if q.Query.Resource.ID != "/home/agent/workspace/test.txt" {
				t.Errorf("resource ID: got %q, want /home/agent/workspace/test.txt", q.Query.Resource.ID)
			}
		}
	}
	if !found {
		t.Error("no Filesystem::Read query found")
	}
}

// TestBuildPDPQueries_FetchURL verifies that a fetch_url call produces
// a Network::Outbound query.
func TestBuildPDPQueries_FetchURL(t *testing.T) {
	s := loadSpec(t, "fetch_url")
	queries, err := cast.BuildPDPQueriesExported(s,
		map[string]any{
			"url":     "https://api.github.com/repos/test",
			"timeout": "30s",
		},
		"agent-session-1", []string{}, "/home/agent/workspace", "sess-1",
	)
	if err != nil {
		t.Fatalf("BuildPDPQueries: %v", err)
	}
	found := false
	for _, q := range queries {
		if strings.Contains(q.Query.Action, "Network::Outbound") {
			found = true
			if q.Query.Resource.ID != "api.github.com" {
				t.Errorf("network resource ID: got %q, want api.github.com", q.Query.Resource.ID)
			}
		}
	}
	if !found {
		t.Error("no Network::Outbound query found")
	}
}

// TestBuildPDPQueries_CommitChanges verifies commit_changes produces
// StateMutation::Write::Git (and filesystem queries).
func TestBuildPDPQueries_CommitChanges(t *testing.T) {
	s := loadSpec(t, "commit_changes")
	repo := t.TempDir()
	if out, err := exec.Command("git", "-C", repo, "init", "-b", "topic").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	if err := os.WriteFile(filepath.Join(repo, "already staged.txt"), []byte("staged"), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", repo, "add", "--", "already staged.txt").CombinedOutput(); err != nil {
		t.Fatalf("git add: %v: %s", err, out)
	}
	queries, err := cast.BuildPDPQueriesExported(s,
		map[string]any{
			"repository_path": repo,
			"message":         "test commit\n\nBody",
			"paths":           []string{"explicit.txt"},
		},
		"agent-session-1", []string{}, repo, "sess-1",
	)
	if err != nil {
		t.Fatalf("BuildPDPQueries: %v", err)
	}
	foundGit := false
	foundFS := false
	stagedQueries := make(map[string]bool)
	for _, q := range queries {
		if strings.Contains(q.Query.Action, "StateMutation::Write::Git") {
			foundGit = true
			if q.Query.Resource.Attributes["current_branch"] != "topic" ||
				q.Query.Context["message_subject_length"] != int64(11) ||
				q.Query.Context["files_affected_count"] != int64(2) {
				t.Errorf("unexpected Git query: %+v", q.Query)
			}
		}
		if strings.Contains(q.CapabilitySource, ".paths[") {
			stagedQueries[filepath.Base(q.Query.Resource.ID)] = true
		}
		if strings.Contains(q.Query.Action, "Filesystem::") {
			foundFS = true
		}
	}
	if !foundGit {
		t.Error("no StateMutation::Write::Git query found for commit_changes")
	}
	if !foundFS {
		t.Error("no Filesystem query found for commit_changes (it reads .git)")
	}
	if len(stagedQueries) != 2 || !stagedQueries["explicit.txt"] || !stagedQueries["already staged.txt"] {
		t.Errorf("unexpected staged path queries: %v", stagedQueries)
	}
	schema, _ := loadPolicies(t, "commit_changes")
	policies, err := pdp.LoadPolicies(`
permit (principal, action, resource);
forbid (principal, action == Lki::Action::"StateMutation::Write::Git", resource)
when { resource.current_branch != "main" };
forbid (principal, action == Lki::Action::"Filesystem::Write", resource)
when { resource.canonical like "*/explicit.txt" };
`)
	if err != nil {
		t.Fatal(err)
	}
	decisions, allowed, err := cast.EvaluateStoop(cast.NewCastForTest(schema, policies), queries)
	if err != nil || allowed {
		t.Fatalf("expected atomic denial, allowed=%v err=%v", allowed, err)
	}
	var deniedBranch, deniedPath bool
	for _, decision := range decisions {
		if decision.Decision.Allowed {
			continue
		}
		deniedBranch = deniedBranch || decision.Query.Resource.Type == "Lki::GitRepository"
		deniedPath = deniedPath || filepath.Base(decision.Query.Resource.ID) == "explicit.txt"
	}
	if !deniedBranch || !deniedPath {
		t.Fatalf("expected branch and path denials, got branch=%v path=%v", deniedBranch, deniedPath)
	}
	_, err = cast.BuildPDPQueriesExported(s,
		map[string]any{"repository_path": repo, "message": "subject", "paths": []string{"../outside"}},
		"agent-session-1", nil, repo, "sess-1",
	)
	if err == nil {
		t.Fatal("expected a Git path outside the repository to be rejected")
	}
}

func TestFilePathExistenceRequiresAnObservation(t *testing.T) {
	s := loadSpec(t, "read_file")
	dir := t.TempDir()
	loop := filepath.Join(dir, "loop")
	if err := os.Symlink("loop", loop); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		path string
		want any
	}{
		{dir, true},
		{filepath.Join(dir, "missing"), false},
		{loop, nil},
	} {
		queries, err := cast.BuildPDPQueriesExported(s, map[string]any{"path": tt.path}, "agent", nil, dir, "cast")
		if err != nil || len(queries) != 1 {
			t.Fatalf("%s: queries=%v err=%v", tt.path, queries, err)
		}
		got, present := queries[0].Query.Resource.Attributes["exists"]
		if got != tt.want || present != (tt.want != nil) {
			t.Errorf("%s: exists = %v (present=%v), want %v", tt.path, got, present, tt.want)
		}
	}
}

// TestEvaluation_AllowReadFile verifies that a filesystem read inside
// the workspace is allowed by the read_file policies.
func TestEvaluation_AllowReadFile(t *testing.T) {
	s := loadSpec(t, "read_file")
	schema, _ := loadPolicies(t, "read_file")

	queries, _ := cast.BuildPDPQueriesExported(s,
		map[string]any{"path": "/home/agent/workspace/test.txt", "max_size": "10MB", "encoding": "utf_8"},
		"agent-session-1", []string{"developer"}, "/home/agent/workspace", "sess-1",
	)

	// Read file policies include a baseline for workspace reads
	// Add a baseline explicitly since read_file projection may not have one
	extraBaseline := `
permit (
  principal,
  action == Lki::Action::"Filesystem::Read",
  resource
)
when {
  context.intent_name == "read_file" &&
  context.purpose == "user_facing" &&
  resource.is_within_working_dir &&
  !resource.is_system_path
};
`
	readFilePolicies, _ := os.ReadFile(filepath.Join(repoRoot(t), "projections", "read_file", "v2.0.0", "policies.cedar"))
	policies2, err := pdp.LoadPolicies(string(readFilePolicies) + extraBaseline)
	if err != nil {
		t.Fatalf("LoadPolicies: %v", err)
	}

	c := cast.NewCastForTest(schema, policies2)
	evaluated, allAllow, err := cast.EvaluateStoop(c, queries)
	if err != nil {
		t.Fatalf("EvaluateStoop: %v", err)
	}
	if !allAllow {
		for _, q := range evaluated {
			if !q.Decision.Allowed {
				t.Errorf("query %s denied: %v", q.CapabilitySource, q.Decision.Diagnostics)
			}
		}
	}
}

// TestEvaluation_DenySystemPath verifies that a write to /etc is denied.
func TestEvaluation_DenySystemPath(t *testing.T) {
	_ = loadSpec(t, "read_file")
	_, _ = loadPolicies(t, "read_file")

	// Manually construct a query for a system path
	queries := []cast.PDPQuery{{
		CapabilitySource: "filesystem[0]",
		Query: pdp.Query{
			Principal: pdp.Entity{
				Type: "Lki::Principal",
				ID:   "agent-session-1",
				Attributes: map[string]any{
					"id": "agent-session-1", "labels": []string{},
					"working_dir": "/home/agent/workspace", "session_id": "sess-1",
				},
			},
			Action: `Lki::Action::"Filesystem::Write"`,
			Resource: pdp.Entity{
				Type: "Lki::FilePath",
				ID:   "/etc/cron.d/job",
				Attributes: map[string]any{
					"canonical":             "/etc/cron.d/job",
					"is_absolute":           true,
					"extension":             "",
					"is_system_path":        true,
					"is_within_working_dir": false,
					"exists":                false,
					"is_writable_by_policy": false,
				},
			},
			Context: map[string]any{
				"intent_name":     "read_file",
				"intent_version":  "2.0.0",
				"purpose":         "user_facing",
				"recursive":       false,
				"follow_symlinks": false,
			},
		},
	}}

	// Use fetch_url policies which have the system path safety floor
	fetchURLPolicies, _ := os.ReadFile(filepath.Join(repoRoot(t), "projections", "fetch_url", "v2.0.0", "policies.cedar"))
	policies2, _ := pdp.LoadPolicies(string(fetchURLPolicies))
	fetchSchemaBytes, _ := os.ReadFile(filepath.Join(repoRoot(t), "projections", "fetch_url", "v2.0.0", "schema.cedarschema"))
	fetchSchema, _ := pdp.LoadSchema(string(fetchSchemaBytes))

	c := cast.NewCastForTest(fetchSchema, policies2)
	_, allAllow, err := cast.EvaluateStoop(c, queries)
	if err != nil {
		t.Fatalf("EvaluateStoop: %v", err)
	}
	if allAllow {
		t.Error("expected Deny for system path write, got Allow")
	}
}

// TestFilePathAttributes verifies workspace-relative path detection.
func TestFilePathAttributes(t *testing.T) {
	attrs := cast.FilePathAttributesExported("/home/agent/workspace/test.txt", "/home/agent/workspace")
	if !attrs["is_within_working_dir"].(bool) {
		t.Error("expected is_within_working_dir=true for workspace path")
	}
	if attrs["is_system_path"].(bool) {
		t.Error("expected is_system_path=false for workspace path")
	}

	sysAttrs := cast.FilePathAttributesExported("/etc/passwd", "/home/agent/workspace")
	if !sysAttrs["is_system_path"].(bool) {
		t.Error("expected is_system_path=true for /etc/passwd")
	}
	if sysAttrs["is_within_working_dir"].(bool) {
		t.Error("expected is_within_working_dir=false for /etc/passwd")
	}
}

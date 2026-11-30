package resolver_test

// demo_test.go: end-to-end integration tests that prove the resolver
// actually transforms files.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/playgroundlogic/lki/internal/agent"
	"github.com/playgroundlogic/lki/internal/cast"
	"github.com/playgroundlogic/lki/internal/flightplan"
	"github.com/playgroundlogic/lki/internal/resolver"
)

// TestReadFile_Real verifies read_file actually reads a file.
func TestReadFile_Real(t *testing.T) {
	dir := t.TempDir()
	content := "Hello, LKI!\nLine 2\n"
	testFile := filepath.Join(dir, "test.txt")
	os.WriteFile(testFile, []byte(content), 0644)

	r := resolver.NewResolver(filepath.Join(repoRoot(t), "specs", "cli"), dir)
	params := map[string]any{
		"path": testFile, "encoding": "utf_8", "max_size": "10MB",
	}

	result := r.Execute("read_file", params)
	if result.Error != nil {
		t.Fatalf("read_file failed: %v", result.Error)
	}
	out := result.Output.(map[string]any)
	if !strings.Contains(out["content"].(string), "Hello, LKI!") {
		t.Errorf("content not in output: %v", out["content"])
	}
}

// TestWriteFile_Real verifies write_file actually writes a file.
func TestWriteFile_Real(t *testing.T) {
	dir := t.TempDir()
	outFile := filepath.Join(dir, "output.yaml")

	r := resolver.NewResolver(filepath.Join(repoRoot(t), "specs", "cli"), dir)
	result := r.Execute("write_file", map[string]any{
		"path": outFile, "content": "key: value\n",
		"mode": "replace", "atomic": false, "encoding": "utf_8",
		"fsync": false, "create_parents": false,
	})
	if result.Error != nil {
		t.Fatalf("write_file failed: %v", result.Error)
	}
	data, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatalf("file not created: %v", err)
	}
	if !strings.Contains(string(data), "key: value") {
		t.Errorf("file content wrong: %q", string(data))
	}
}

// TestRemoveFiles_Real verifies remove_files actually removes files.
func TestRemoveFiles_Real(t *testing.T) {
	dir := t.TempDir()
	toRemove := filepath.Join(dir, "to_remove.txt")
	os.WriteFile(toRemove, []byte("delete me"), 0644)

	r := resolver.NewResolver(filepath.Join(repoRoot(t), "specs", "cli"), dir)
	result := r.Execute("remove_files", map[string]any{
		"paths": []string{toRemove}, "recursive": false, "force": false,
	})
	if result.Error != nil {
		t.Fatalf("remove_files failed: %v", result.Error)
	}
	if _, err := os.Stat(toRemove); !os.IsNotExist(err) {
		t.Error("file was not removed")
	}
}

// TestListDirectory_Real verifies list_directory actually lists a directory.
func TestListDirectory_Real(t *testing.T) {
	// list_directory uses GNU find -printf; skip on macOS
	cmd := &resolver.ResolvedCommand{Args: []string{"find", "--version"}, WorkingDir: os.TempDir(), Env: resolver.DefaultEnv}
	ver := resolver.Execute(context.Background(), cmd, 5*time.Second)
	if ver.Error != nil || !strings.Contains(string(ver.Stdout)+string(ver.Stderr), "GNU") {
		t.Skip("GNU find not available; list_directory spec requires -printf")
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0644)
	os.WriteFile(filepath.Join(dir, "b.json"), []byte("{}"), 0644)

	r := resolver.NewResolver(filepath.Join(repoRoot(t), "specs", "cli"), dir)
	result := r.Execute("list_directory", map[string]any{
		"path": dir, "recursive": false, "type_filter": "all",
		"include_hidden": false, "follow_symlinks": false, "max_entries": 1000,
	})
	if result.Error != nil {
		t.Fatalf("list_directory failed: %v", result.Error)
	}
	out := result.Output.(map[string]any)
	raw := out["raw_output"].(string)
	if !strings.Contains(raw, "a.txt") || !strings.Contains(raw, "b.json") {
		t.Errorf("listing missing files: %q", raw)
	}
}

// TestCommitChanges_Real verifies commit_changes actually commits.
func TestCommitChanges_Real(t *testing.T) {
	dir := t.TempDir()
	if err := initGitRepo(dir); err != nil {
		t.Skipf("git not available: %v", err)
	}

	testFile := filepath.Join(dir, "test.txt")
	os.WriteFile(testFile, []byte("content"), 0644)

	r := resolver.NewResolver(filepath.Join(repoRoot(t), "specs", "cli"), dir)
	r.Timeout = 30 * time.Second

	result := r.Execute("commit_changes", map[string]any{
		"repository_path": dir,
		"message":         "Test commit from LKI resolver",
		"paths":           []string{"test.txt"},
		"allow_empty":     false,
		"sign":            false,
	})
	if result.Error != nil {
		t.Fatalf("commit_changes failed: %v", result.Error)
	}

	// Verify via git log
	verifyCmd := &resolver.ResolvedCommand{
		Args:       []string{"git", "log", "--oneline", "-1"},
		WorkingDir: dir,
		Env:        resolver.DefaultEnv,
	}
	env := append(resolver.DefaultEnv,
		"GIT_AUTHOR_NAME=LKI Test",
		"GIT_AUTHOR_EMAIL=test@lki.test",
		"GIT_COMMITTER_NAME=LKI Test",
		"GIT_COMMITTER_EMAIL=test@lki.test",
	)
	verifyCmd.Env = env
	logResult := resolver.Execute(context.Background(), verifyCmd, 10*time.Second)
	if logResult.Success() {
		t.Logf("git log: %s", string(logResult.Stdout))
	}
}

// TestDemoScenario_WithRealResolver is the headline integration test.
// After the cast, the workspace contains actual YAML files.
func TestDemoScenario_WithRealResolver(t *testing.T) {
	root := repoRoot(t)
	workspace := t.TempDir()
	configsDir := filepath.Join(workspace, "configs")
	os.MkdirAll(configsDir, 0755)

	dbJSON := map[string]any{"host": "localhost", "port": 5432, "name": "mydb"}
	apiJSON := map[string]any{"base_url": "https://api.example.com", "timeout": 30}
	dbJSONPath := filepath.Join(configsDir, "db.json")
	apiJSONPath := filepath.Join(configsDir, "api.json")
	dbYAMLPath := filepath.Join(configsDir, "db.yaml")
	apiYAMLPath := filepath.Join(configsDir, "api.yaml")

	writeJSON(t, dbJSONPath, dbJSON)
	writeJSON(t, apiJSONPath, apiJSON)

	if err := initGitRepo(workspace); err != nil {
		t.Skipf("git not available: %v", err)
	}

	plan := compileDemoPlan(t, workspace, root)

	r := resolver.NewResolver(filepath.Join(root, "specs", "cli"), workspace)
	r.Timeout = 30 * time.Second

	base := time.Date(2026, 5, 20, 10, 0, 0, 0, time.UTC)
	c, err := cast.NewCast(plan, cast.Config{
		CastID:   "demo-real",
		SpecsDir: filepath.Join(root, "specs", "cli"),
		QuillDir: t.TempDir(),
		Executor: r,
		Now:      fixedClockFrom(base),
		Verbose:  true,
	})
	if err != nil {
		t.Fatalf("NewCast: %v", err)
	}

	dbYAMLContent := "host: localhost\nport: 5432\nname: mydb\n"
	apiYAMLContent := "base_url: https://api.example.com\ntimeout: 30\n"

	script := []agent.Action{
		{ToolName: "read_file", Input: map[string]any{"path": dbJSONPath, "encoding": "utf_8", "max_size": "10MB"}},
		{ToolName: "write_file", Input: map[string]any{"path": dbYAMLPath, "content": dbYAMLContent, "mode": "replace", "atomic": false, "encoding": "utf_8", "fsync": false, "create_parents": false}},
		{ToolName: "remove_files", Input: map[string]any{"paths": []string{dbJSONPath}, "recursive": false, "force": false}},
		{ToolName: "read_file", Input: map[string]any{"path": apiJSONPath, "encoding": "utf_8", "max_size": "10MB"}},
		{ToolName: "write_file", Input: map[string]any{"path": apiYAMLPath, "content": apiYAMLContent, "mode": "replace", "atomic": false, "encoding": "utf_8", "fsync": false, "create_parents": false}},
		{ToolName: "remove_files", Input: map[string]any{"paths": []string{apiJSONPath}, "recursive": false, "force": false}},
		{ToolName: "commit_changes", Input: map[string]any{"repository_path": workspace, "message": "Migrate configs to YAML", "paths": []string{"configs/db.yaml", "configs/api.yaml"}, "allow_empty": false, "sign": false}},
	}

	ag := agent.NewScriptedAgent(script)
	reason, err := c.Run(context.Background(), ag)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if reason != cast.RecallAgentComplete {
		t.Errorf("RecallReason: got %q, want agent_complete", reason)
	}

	// ── THE HEADLINE ASSERTIONS ───────────────────────────────────────────────
	if _, err := os.Stat(dbYAMLPath); os.IsNotExist(err) {
		t.Error("db.yaml was not created — write_file did not execute")
	}
	if _, err := os.Stat(apiYAMLPath); os.IsNotExist(err) {
		t.Error("api.yaml was not created — write_file did not execute")
	}
	if _, err := os.Stat(dbJSONPath); !os.IsNotExist(err) {
		t.Error("db.json was not removed — remove_files did not execute")
	}
	if _, err := os.Stat(apiJSONPath); !os.IsNotExist(err) {
		t.Error("api.json was not removed — remove_files did not execute")
	}

	for path, want := range map[string]string{dbYAMLPath: dbYAMLContent, apiYAMLPath: apiYAMLContent} {
		got, _ := os.ReadFile(path)
		if string(got) != want {
			t.Errorf("%s content: got %q, want %q", filepath.Base(path), got, want)
		}
	}

	t.Logf("✓ Demo scenario: JSON → YAML migration actually happened")
}

// ── Helpers ───────────────────────────────────────────────────────────────────

func writeJSON(t *testing.T, path string, v any) {
	t.Helper()
	data, _ := json.MarshalIndent(v, "", "  ")
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatalf("write JSON: %v", err)
	}
}

func initGitRepo(dir string) error {
	gitEnv := append(resolver.DefaultEnv,
		"GIT_AUTHOR_NAME=LKI Test",
		"GIT_AUTHOR_EMAIL=test@lki.test",
		"GIT_COMMITTER_NAME=LKI Test",
		"GIT_COMMITTER_EMAIL=test@lki.test",
	)
	for _, args := range [][]string{
		{"git", "-C", dir, "init", "-b", "main"},
		{"git", "-C", dir, "config", "user.email", "test@lki.test"},
		{"git", "-C", dir, "config", "user.name", "LKI Test"},
		{"git", "-C", dir, "commit", "--allow-empty", "-m", "Initial commit"},
	} {
		cmd := &resolver.ResolvedCommand{
			Args: args, WorkingDir: dir, Env: gitEnv,
		}
		result := resolver.Execute(context.Background(), cmd, 10*time.Second)
		if result.Error != nil || result.ExitCode != 0 {
			return fmt.Errorf("%v: exit=%d err=%v stderr=%s",
				args, result.ExitCode, result.Error, result.Stderr)
		}
	}
	return nil
}

func compileDemoPlan(t *testing.T, workspace, root string) *flightplan.CastPlan {
	t.Helper()
	fp := &flightplan.FlightPlan{
		FlightPlanVersion:  "0.1",
		RequiresLKIVersion: "0.2",
		Quarry:             "Migrate JSON config files in ./configs/ to YAML.",
		Bird:               "claude-sonnet-4-6",
		Falconer:           "test@lki.test",
		Scope: flightplan.Scope{
			Workspace: workspace,
			Git:       &flightplan.GitScope{Repo: workspace, Branch: "main", Push: false},
		},
		Budget: flightplan.Budget{Duration: "10m", Tokens: "1.00", Stoops: 50},
		Recall: flightplan.Recall{AbortOn: flightplan.AbortOn{
			ThwartedStoop: flightplan.ThwartedStoopSpec{Value: "any"},
		}},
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

func fixedClockFrom(base time.Time) func() time.Time {
	t := base
	return func() time.Time {
		t = t.Add(time.Millisecond)
		return t
	}
}

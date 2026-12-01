package flightplan_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/playgroundlogic/lki/internal/flightplan"
)

// Tests for #61: the draft's reference and coherence validation rules.

func issuesOf(t *testing.T, err error) []flightplan.ValidationIssue {
	t.Helper()
	if err == nil {
		return nil
	}
	ve, ok := err.(*flightplan.ValidationError)
	if !ok {
		t.Fatalf("unexpected error type %T: %v", err, err)
	}
	return ve.Issues
}

// requireIssue fails unless err holds an issue on field with the given
// severity whose message contains want.
func requireIssue(t *testing.T, err error, sev flightplan.ValidationSeverity, field, want string) {
	t.Helper()
	for _, iss := range issuesOf(t, err) {
		if iss.Field == field && iss.Severity == sev && strings.Contains(iss.Message, want) {
			return
		}
	}
	t.Errorf("no %v issue on %s containing %q; got %v", sev, field, want, err)
}

func forbidIssue(t *testing.T, err error, field string) {
	t.Helper()
	for _, iss := range issuesOf(t, err) {
		if iss.Field == field {
			t.Errorf("unexpected issue on %s: %s", field, iss)
		}
	}
}

func validateFixture(t *testing.T, name string) error {
	t.Helper()
	fp, err := flightplan.LoadFile(filepath.Join(testdataDir(t), name))
	if err != nil {
		t.Fatalf("LoadFile(%s): %v", name, err)
	}
	return flightplan.Validate(fp)
}

const warn, fail = flightplan.ValidationSeverityWarning, flightplan.ValidationSeverityError

func TestValidate_RuleFixtures(t *testing.T) {
	for _, c := range []struct {
		fixture, field, want string
		sev                  flightplan.ValidationSeverity
	}{
		{"warn_workspace_missing.yaml", "scope.workspace", "does not exist", warn},
		{"warn_process_tool.yaml", "scope.process.permit[0]", `tool "jq" is not verified`, warn},
		{"warn_tokens_unlimited.yaml", "budget.tokens", "tenant policy", warn},
		{"warn_git_push_remote_unknown.yaml", "scope.git.push", "remote can't be read", warn},
		{"bad_git_push_no_permit.yaml", "scope.git.push", "permits no host", fail},
		// Every plan: no mews or eyrie registry exists yet.
		{"example3_network.yaml", "bird", "no mews registry", warn},
		{"example3_network.yaml", "falconer", "no eyrie principal registry", warn},
	} {
		t.Run(c.fixture+"/"+c.field, func(t *testing.T) {
			requireIssue(t, validateFixture(t, c.fixture), c.sev, c.field, c.want)
		})
	}
}

// fakeRepo makes dir look like a git repository whose origin is remote.
// No git binary is needed: validation reads .git/config directly.
func fakeRepo(t *testing.T, dir, remote string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := "[core]\n\tbare = false\n"
	if remote != "" {
		cfg += "[remote \"origin\"]\n\turl = " + remote + "\n\tfetch = +refs/heads/*:refs/remotes/origin/*\n"
	}
	if err := os.WriteFile(filepath.Join(dir, ".git", "config"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
}

func pushPlan(repo string, permits ...string) *flightplan.FlightPlan {
	fp := &flightplan.FlightPlan{
		Quarry: "q", Bird: "b", Falconer: "f",
		Scope: flightplan.Scope{
			Workspace: repo,
			Git:       &flightplan.GitScope{Repo: repo, Push: true},
		},
	}
	if permits != nil {
		out := &flightplan.NetworkOutbound{}
		for _, h := range permits {
			out.Permit = append(out.Permit, flightplan.NetworkPermit{Host: h, Port: "443", Protocol: "https"})
		}
		fp.Scope.Network = &flightplan.NetworkScope{Outbound: out}
	}
	return fp
}

func TestValidate_GitPushRemoteHost(t *testing.T) {
	for _, c := range []struct {
		name, remote string
		permits      []string
		wantErr      string // "" = no scope.git.push issue
	}{
		{"scp-like, uncovered", "git@github.com:org/repo.git", []string{"api.example.com"}, `remote host "github.com"`},
		{"scp-like, covered", "git@github.com:org/repo.git", []string{"github.com"}, ""},
		{"https, wildcard", "https://git.example.com/org/repo.git", []string{"*.example.com"}, ""},
		{"ssh with port", "ssh://git@git.example.com:2222/org/repo.git", []string{"other.example.org"}, `remote host "git.example.com"`},
		{"local remote, no network", "/srv/git/repo.git", nil, ""},
		{"file URL, no network", "file:///srv/git/repo.git", nil, ""},
		{"remote host, no network", "https://github.com/org/repo.git", nil, "scope.network is not declared"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			fakeRepo(t, dir, c.remote)
			err := flightplan.Validate(pushPlan(dir, c.permits...))
			if c.wantErr == "" {
				forbidIssue(t, err, "scope.git.push")
				return
			}
			requireIssue(t, err, fail, "scope.git.push", c.wantErr)
		})
	}
}

func TestValidate_GitRepoMustBeARepository(t *testing.T) {
	dir := t.TempDir()
	for d := dir; filepath.Dir(d) != d; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			t.Skipf("TMPDIR %s is inside a git repository", dir)
		}
	}
	fp := pushPlan(dir)
	fp.Scope.Git.Push = false
	requireIssue(t, flightplan.Validate(fp), fail, "scope.git.repo", "is not inside a git repository")

	// A subdirectory of a repository is inside it.
	fakeRepo(t, dir, "")
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	fp.Scope.Workspace, fp.Scope.Git.Repo = sub, sub
	forbidIssue(t, flightplan.Validate(fp), "scope.git.repo")
}

func TestValidate_GitRepoLinkedWorktree(t *testing.T) {
	mainRepo := t.TempDir()
	fakeRepo(t, mainRepo, "git@github.com:org/repo.git")
	wtGit := filepath.Join(mainRepo, ".git", "worktrees", "wt")
	if err := os.MkdirAll(wtGit, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wtGit, "commondir"), []byte("../..\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wt := t.TempDir()
	if err := os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: "+wtGit+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := flightplan.Validate(pushPlan(wt, "api.example.com"))
	forbidIssue(t, err, "scope.git.repo")
	requireIssue(t, err, fail, "scope.git.push", `remote host "github.com"`)
}

func TestValidate_WorkspaceNotADirectory(t *testing.T) {
	f := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(f, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	fp := &flightplan.FlightPlan{Quarry: "q", Bird: "b", Falconer: "f", Scope: flightplan.Scope{Workspace: f}}
	requireIssue(t, flightplan.Validate(fp), fail, "scope.workspace", "is not a directory")

	fp.Scope.Workspace = filepath.Dir(f)
	forbidIssue(t, flightplan.Validate(fp), "scope.workspace")
}

func TestCompile_StrictFailsOnWarnings(t *testing.T) {
	fp, err := flightplan.LoadFile(filepath.Join(testdataDir(t), "warn_tokens_unlimited.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := flightplan.CompileConfig{SpecsDir: specsDir(t), CompilerVersion: "test"}
	plan, err := flightplan.Compile(fp, cfg)
	if err != nil {
		t.Fatalf("non-strict compile: %v", err)
	}
	found := false
	for _, w := range plan.Warnings {
		found = found || w.Field == "budget.tokens"
	}
	if !found {
		t.Errorf("plan.Warnings lacks the budget.tokens warning: %v", plan.Warnings)
	}
	cfg.Strict = true
	if _, err := flightplan.Compile(fp, cfg); err == nil || !strings.Contains(err.Error(), "budget.tokens") {
		t.Errorf("strict compile: got %v, want failure naming budget.tokens", err)
	}
}

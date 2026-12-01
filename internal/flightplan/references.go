package flightplan

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// Reference validation: format/flight-plan/v0.1/FLIGHT_PLAN_FORMAT.md §validation-rules.
// These checks look at the machine the compiler runs on (the workspace and
// repository on disk) or at registries that don't exist yet; where a
// registry is missing they warn, so --strict can refuse an unverified plan.

func validateReferences(fp *FlightPlan) []ValidationIssue {
	var issues []ValidationIssue

	// No mews (bird) or eyrie (principal) registry exists yet.
	if fp.Bird != "" {
		issues = append(issues, warnIssue("bird",
			fmt.Sprintf("bird %q is not verified: no mews registry is available", fp.Bird)))
	}
	if fp.Falconer != "" {
		issues = append(issues, warnIssue("falconer",
			fmt.Sprintf("falconer %q is not verified: no eyrie principal registry is available", fp.Falconer)))
	}

	if ws := fp.Scope.Workspace; ws != "" && filepath.IsAbs(ws) {
		switch info, err := os.Stat(ws); {
		case errors.Is(err, fs.ErrNotExist):
			issues = append(issues, warnIssue("scope.workspace",
				fmt.Sprintf("workspace %q does not exist", ws)))
		case err != nil:
			issues = append(issues, warnIssue("scope.workspace",
				fmt.Sprintf("workspace %q can't be checked: %v", ws, err)))
		case !info.IsDir():
			issues = append(issues, errIssue("scope.workspace",
				fmt.Sprintf("workspace %q is not a directory", ws)))
		}
	}

	if repo := gitRepoPath(fp); repo != "" && filepath.IsAbs(repo) {
		if _, err := os.Stat(repo); errors.Is(err, fs.ErrNotExist) {
			issues = append(issues, warnIssue("scope.git.repo",
				fmt.Sprintf("git.repo %q does not exist, so it can't be checked as a git repository", repo)))
		} else if _, ok := findGitDir(repo); !ok {
			issues = append(issues, errIssue("scope.git.repo",
				fmt.Sprintf("git.repo %q is not inside a git repository", repo)))
		}
	}

	if fp.Scope.Process != nil {
		for i, p := range fp.Scope.Process.Permit {
			issues = append(issues, warnIssue(fmt.Sprintf("scope.process.permit[%d]", i),
				fmt.Sprintf("tool %q is not verified: the tool registry (registries/tools/v0.2) has no entries yet", p.Tool)))
		}
	}

	if fp.Budget.Tokens == "unlimited" {
		issues = append(issues, warnIssue("budget.tokens",
			"tokens: unlimited is not checked against tenant policy (none is available); production casts may refuse it"))
	}

	return issues
}

// validateGitPush checks that a pushing cast can reach its git remote:
// the network scope must permit the remote's host. A remote on the local
// filesystem needs no network.
func validateGitPush(fp *FlightPlan) []ValidationIssue {
	g := fp.Scope.Git
	if g == nil || !g.Push {
		return nil
	}
	host, local, found := gitRemoteHost(gitRepoPath(fp))
	if found && local {
		return nil
	}
	if fp.Scope.Network == nil {
		return []ValidationIssue{errIssue("scope.git.push",
			"git.push is true but scope.network is not declared; the git remote won't be reachable")}
	}
	out := fp.Scope.Network.Outbound
	if out != nil && out.Default == "permit_all" {
		return nil
	}
	if !found {
		if out == nil || len(out.Permit) == 0 {
			return []ValidationIssue{errIssue("scope.git.push",
				"git.push is true but scope.network.outbound permits no host; the git remote won't be reachable")}
		}
		return []ValidationIssue{warnIssue("scope.git.push",
			"git.push is true but the repository's remote can't be read; check that a scope.network.outbound.permit covers it")}
	}
	if out != nil {
		for _, p := range out.Permit {
			if hostMatches(p.Host, host) {
				return nil
			}
		}
	}
	return []ValidationIssue{errIssue("scope.git.push",
		fmt.Sprintf("git.push is true but no scope.network.outbound.permit covers the git remote host %q", host))}
}

// gitRepoPath is scope.git.repo, defaulting to the workspace.
func gitRepoPath(fp *FlightPlan) string {
	if fp.Scope.Git == nil {
		return ""
	}
	if fp.Scope.Git.Repo != "" {
		return fp.Scope.Git.Repo
	}
	return fp.Scope.Workspace
}

// findGitDir walks up from dir to the repository holding it and returns
// the directory with the repository's config (for a linked worktree, the
// main repository's git directory).
func findGitDir(dir string) (string, bool) {
	for d := filepath.Clean(dir); ; d = filepath.Dir(d) {
		dotgit := filepath.Join(d, ".git")
		info, err := os.Stat(dotgit)
		if err == nil && info.IsDir() {
			return dotgit, true
		}
		if err == nil && info.Mode().IsRegular() {
			return gitDirFromFile(dotgit, d)
		}
		if filepath.Dir(d) == d {
			return "", false
		}
	}
}

// gitDirFromFile follows a ".git" file ("gitdir: <path>") and its
// commondir, as written for linked worktrees and submodules.
func gitDirFromFile(dotgit, base string) (string, bool) {
	b, err := os.ReadFile(dotgit)
	if err != nil {
		return "", false
	}
	line := strings.TrimSpace(string(b))
	gitdir, ok := strings.CutPrefix(line, "gitdir:")
	if !ok {
		return "", false
	}
	gitdir = strings.TrimSpace(gitdir)
	if !filepath.IsAbs(gitdir) {
		gitdir = filepath.Join(base, gitdir)
	}
	if c, err := os.ReadFile(filepath.Join(gitdir, "commondir")); err == nil {
		common := strings.TrimSpace(string(c))
		if !filepath.IsAbs(common) {
			common = filepath.Join(gitdir, common)
		}
		gitdir = common
	}
	if info, err := os.Stat(gitdir); err != nil || !info.IsDir() {
		return "", false
	}
	return gitdir, true
}

// gitRemoteHost reads the push remote's URL from the repository config:
// "origin", or the only remote when there is exactly one. local reports a
// remote on the filesystem; found is false when no remote can be read.
func gitRemoteHost(repo string) (host string, local, found bool) {
	if repo == "" {
		return "", false, false
	}
	gitdir, ok := findGitDir(repo)
	if !ok {
		return "", false, false
	}
	remotes := readGitRemotes(filepath.Join(gitdir, "config"))
	u, ok := remotes["origin"]
	if !ok && len(remotes) == 1 {
		for _, v := range remotes {
			u = v
		}
		ok = true
	}
	if !ok || u == "" {
		return "", false, false
	}
	return remoteURLHost(u)
}

// readGitRemotes returns remote name → url from a git config file. It
// reads [remote "<name>"] sections only and ignores includes and
// url.<base>.insteadOf rewrites.
func readGitRemotes(path string) map[string]string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	remotes := map[string]string{}
	current := ""
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		if strings.HasPrefix(line, "[") {
			current = ""
			if name, ok := strings.CutPrefix(strings.TrimSuffix(line, "]"), `[remote "`); ok {
				current = strings.TrimSuffix(name, `"`)
			}
			continue
		}
		if current == "" {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if ok && strings.EqualFold(strings.TrimSpace(k), "url") {
			if _, seen := remotes[current]; !seen {
				remotes[current] = strings.Trim(strings.TrimSpace(v), `"`)
			}
		}
	}
	return remotes
}

// remoteURLHost extracts the host from a git remote URL: scheme URLs
// (https://, ssh://, git://), scp-like "user@host:path", and local paths
// or file:// URLs (local = true).
func remoteURLHost(remote string) (host string, local, found bool) {
	if strings.Contains(remote, "://") {
		u, err := url.Parse(remote)
		if err != nil {
			return "", false, false
		}
		if u.Scheme == "file" {
			return "", true, true
		}
		if h := u.Hostname(); h != "" {
			return strings.ToLower(h), false, true
		}
		return "", false, false
	}
	if filepath.IsAbs(remote) || strings.HasPrefix(remote, ".") {
		return "", true, true
	}
	// scp-like syntax: [user@]host:path, where host has no slash.
	if i := strings.Index(remote, ":"); i > 0 && !strings.Contains(remote[:i], "/") {
		h := remote[:i]
		if at := strings.LastIndex(h, "@"); at >= 0 {
			h = h[at+1:]
		}
		return strings.ToLower(h), false, h != ""
	}
	// Anything else is a path relative to the repository.
	return "", true, true
}

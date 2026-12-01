package cast

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/playgroundlogic/lki/internal/gitsecurity"
)

type gitContext struct {
	branch      string
	detached    bool
	inProgress  bool
	hasChanges  bool
	remoteCount int64
	staged      []string
}

func observeGit(repo string) (gitContext, error) {
	var result gitContext
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	run := func(args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, "git", append(append(gitsecurity.ConfigArgs(), "-C", repo), args...)...)
		for _, variable := range os.Environ() {
			if !strings.HasPrefix(variable, "GIT_") {
				cmd.Env = append(cmd.Env, variable)
			}
		}
		cmd.Env = append(cmd.Env, "GIT_OPTIONAL_LOCKS=0")
		out, err := cmd.Output()
		return string(out), err
	}
	root, err := run("rev-parse", "--show-toplevel")
	if err != nil || ResolvePath(strings.TrimSuffix(root, "\n")) != repo {
		return result, fmt.Errorf("expected a Git working tree root")
	}
	branch, err := run("symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 {
			return result, fmt.Errorf("observe Git branch: %w", err)
		}
		result.detached = true
	}
	result.branch = strings.TrimSuffix(branch, "\n")
	status, err := run("status", "--porcelain=v1", "-z")
	if err != nil {
		return result, fmt.Errorf("observe Git status: %w", err)
	}
	result.hasChanges = status != ""
	remote, err := run("remote")
	if err != nil {
		return result, fmt.Errorf("observe Git remotes: %w", err)
	}
	result.remoteCount = int64(len(strings.Fields(remote)))
	for _, marker := range []string{"MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "BISECT_START", "rebase-merge", "rebase-apply", "sequencer"} {
		path, err := run("rev-parse", "--git-path", marker)
		if err != nil {
			return result, fmt.Errorf("observe Git operation: %w", err)
		}
		path = strings.TrimSuffix(path, "\n")
		if !filepath.IsAbs(path) {
			path = filepath.Join(repo, path)
		}
		if _, err := os.Lstat(path); err == nil {
			result.inProgress = true
			break
		} else if !os.IsNotExist(err) {
			return result, fmt.Errorf("observe Git operation: %w", err)
		}
	}
	staged, err := run("diff", "--cached", "--no-ext-diff", "--name-only", "--no-renames", "-z", "--")
	if err != nil {
		return result, fmt.Errorf("observe Git index: %w", err)
	}
	if staged != "" {
		result.staged = strings.Split(strings.TrimSuffix(staged, "\x00"), "\x00")
	}
	return result, nil
}

func gitPolicyPaths(repo string, explicit any, staged []string) ([]string, error) {
	var requested []string
	switch paths := explicit.(type) {
	case nil:
	case []string:
		requested = paths
	case []any:
		for _, item := range paths {
			path, ok := item.(string)
			if !ok {
				return nil, rejectRequest("commit_changes paths must be a list of strings")
			}
			requested = append(requested, path)
		}
	default:
		return nil, rejectRequest("commit_changes paths must be a list of file paths")
	}
	seen := make(map[string]bool)
	var result []string
	add := func(path string, exact bool) error {
		canonical := canonicalizePath(path, repo)
		if path == "" || canonical == repo || !IsWithinDir(canonical, repo) {
			return rejectRequest("commit_changes path %q is not inside the repository", path)
		}
		if exact {
			// An explicit directory would cause git add to discover paths after
			// authorization. Require individual paths for the staged-path policy.
			if info, err := os.Stat(canonical); err == nil && info.IsDir() {
				return rejectRequest("commit_changes path %q is a directory; list each file to stage (including deleted files) in paths", path)
			} else if err != nil && !os.IsNotExist(err) {
				return fmt.Errorf("inspect Git path: %w", err)
			}
		}
		if !seen[canonical] {
			seen[canonical] = true
			result = append(result, canonical)
		}
		return nil
	}
	for _, path := range requested {
		if err := add(path, true); err != nil {
			return nil, err
		}
	}
	for _, path := range staged {
		if err := add(path, false); err != nil {
			return nil, err
		}
	}
	return result, nil
}

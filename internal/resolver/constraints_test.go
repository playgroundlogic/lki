package resolver

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/playgroundlogic/lki/internal/spec"
)

func TestEveryShippedResolverConstraint(t *testing.T) {
	dir := t.TempDir()
	repo := filepath.Join(dir, "repository")
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, output)
		}
	}
	git("init", "-b", "main", repo)
	git("-C", repo, "-c", "user.name=Test", "-c", "user.email=test@example.test", "commit", "--allow-empty", "-m", "Initial commit")
	git("-C", repo, "checkout", "--detach")
	if err := os.WriteFile(filepath.Join(repo, ".git", "BISECT_START"), []byte("main\n"), 0600); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, []byte("content"), 0600); err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct {
		value  any
		params map[string]any
	}{
		"no shell metacharacters ($, \x60, ;, |, &, <, >, *, ?, [, newline) in path strings": {[]string{"normal", "has*star"}, nil},
		"no shell metacharacters in path string":                                             {"has*star", nil},
		"no shell metacharacters in path strings":                                            {[]any{"normal", "has*star"}, nil},
		"path with .. components rejected unless explicit policy permits":                    {"a/../b", nil},
		"paths with .. components rejected unless explicit policy permits traversal":         {[]string{"normal", "a/../b"}, nil},
		"no path may be the current working directory or any ancestor of working_dir":        {[]string{"file", dir}, nil},
		"must match /^[0-7]{3,4}$/":                                                          {"0899", nil},
		encodingRule:                                                                         {"é", map[string]any{"encoding": "ascii"}},
		"no nested quantifiers; pattern length <= 256 chars":                                 {"(a+)+", nil},
		"when pattern_type is perl, no nested quantifiers and no recursive subpatterns":      {"(a+)+", map[string]any{"pattern_type": "perl"}},
		"pattern length <= 1024 characters":                                                  {strings.Repeat("a", 1025), nil},
		"must be a valid glob pattern with no shell metacharacters beyond [, ], *, ?":        {"[unfinished", nil},
		"stat(path).type must be S_IFREG (regular file)":                                     {dir, nil},
		"stat(path).size must be <= max_size":                                                {file, map[string]any{"max_size": "1B"}},
		"must canonicalize and be a git working tree root":                                   {dir, nil},
		"all paths must canonicalize within repository_path":                                 {[]string{"normal", "../outside"}, map[string]any{"repository_path": repo}},
		"non-empty; max 8192 characters; no trailing whitespace per line":                    {"trailing space \nbody", nil},
		"no rebase, merge, cherry-pick, or bisect in progress":                               {repo, nil},
		"HEAD must not be detached":                                                          {repo, nil},
	}
	files, err := filepath.Glob("../../specs/cli/*/v2.0.0.yaml")
	if err != nil || len(files) == 0 {
		t.Fatalf("find shipped specs: %v", err)
	}
	for _, path := range files {
		s, err := spec.LoadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for category, rules := range s.Spec.ResolverConstraints {
			for _, rule := range rules {
				t.Run(s.Spec.Intent+"/"+category+"/"+rule.Parameter+"/"+rule.Rule, func(t *testing.T) {
					test, ok := cases[rule.Rule]
					if !ok {
						t.Fatal("missing test case for shipped declaration")
					}
					params := make(map[string]any)
					for key, value := range test.params {
						params[key] = value
					}
					params[rule.Parameter] = test.value
					// Keep only this declaration so another rule cannot mask a failure.
					one := *s
					one.Spec.ResolverConstraints = map[string][]spec.ResolverConstraint{category: {rule}}
					check := resolverConstraint(rule.Rule, params, dir)
					if check == nil {
						t.Fatal("shipped rule is unknown")
					}
					found := false
					for _, failure := range checkResolverConstraints(&one, params, dir) {
						found = found || failure.Parameter == rule.Parameter && strings.Contains(failure.Message, rule.Rule)
					}
					if !found {
						t.Fatal("invalid input passed the declared rule")
					}
				})
			}
		}
	}
}

func TestUnknownResolverConstraintFailsWhenParameterIsAbsent(t *testing.T) {
	s := &spec.Spec{}
	s.Spec.ResolverConstraints = map[string][]spec.ResolverConstraint{
		"unsupported": {{Parameter: "optional_path", Rule: "unimplemented validation"}},
	}
	result := ValidateParameters(s, map[string]any{})
	if result.Valid || len(result.Errors) != 1 || !strings.Contains(result.Errors[0].Message, "unknown resolver constraint") {
		t.Fatalf("expected unknown rule error, got %+v", result)
	}
}

func TestPerlConstraintAllowsBoundedLookarounds(t *testing.T) {
	check := resolverConstraint(
		"when pattern_type is perl, no nested quantifiers and no recursive subpatterns",
		map[string]any{"pattern_type": "perl"}, "",
	)
	for _, pattern := range []string{"(?<=prefix)word(?=suffix)", "(?=(?=word)word)word", "(?>one|two)word", `\Q(?=literal)\E`, "[[:alpha:](?=]+"} {
		if err := check(pattern); err != nil {
			t.Errorf("bounded pattern %q: %v", pattern, err)
		}
	}
	for _, pattern := range []string{"(?=(a+)+)", "(?>(a+)+)", "(?R)", "(?1)"} {
		if err := check(pattern); err == nil {
			t.Errorf("accepted unbounded pattern %q", pattern)
		}
	}
}

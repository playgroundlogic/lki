package resolver

import (
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"regexp/syntax"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/playgroundlogic/lki/internal/gitsecurity"
	"github.com/playgroundlogic/lki/internal/spec"
)

type constraintCheck func(string) error

func checkResolverConstraints(s *spec.Spec, params map[string]any, workspace string) []ValidationError {
	return checkConstraints(s, params, workspace, false)
}

// CheckRawPathConstraints checks rules that depend on the caller's original
// spelling before a cast cleans paths for Cedar and execution.
func CheckRawPathConstraints(s *spec.Spec, params map[string]any) []ValidationError {
	return checkConstraints(s, params, "", true)
}

func checkConstraints(s *spec.Spec, params map[string]any, workspace string, rawPathsOnly bool) []ValidationError {
	var failures []ValidationError
	for _, entries := range s.Spec.ResolverConstraints {
		for _, entry := range entries {
			if rawPathsOnly && !rawPathRule(entry.Rule) {
				continue
			}
			report := func(err error) {
				failures = append(failures, ValidationError{Parameter: entry.Parameter, Message: err.Error()})
			}
			check := resolverConstraint(entry.Rule, params, workspace)
			if check == nil {
				report(fmt.Errorf("unknown resolver constraint %q", entry.Rule))
				continue
			}
			value := params[entry.Parameter]
			checkOne := func(value any) {
				if _, binary := value.([]byte); binary && entry.Rule == encodingRule {
					return
				}
				text, ok := value.(string)
				if !ok {
					report(fmt.Errorf("constraint %q requires a string, got %T", entry.Rule, value))
					return
				}
				if err := check(text); err != nil {
					report(err)
				}
			}
			switch values := value.(type) {
			case nil:
			case []string:
				for _, item := range values {
					checkOne(item)
				}
			case []any:
				for _, item := range values {
					checkOne(item)
				}
			default:
				checkOne(value)
			}
		}
	}
	return failures
}

func rawPathRule(rule string) bool {
	switch rule {
	case shellPathRule, shellPathsRule, shellListedPathRule, traversePathRule, traversePathsRule:
		return true
	default:
		return false
	}
}

const (
	encodingRule        = "must decode successfully using encoding when content is string"
	shellPathRule       = "no shell metacharacters in path string"
	shellPathsRule      = "no shell metacharacters in path strings"
	shellListedPathRule = "no shell metacharacters ($, `, ;, |, &, <, >, *, ?, [, newline) in path strings"
	traversePathRule    = "path with .. components rejected unless explicit policy permits"
	traversePathsRule   = "paths with .. components rejected unless explicit policy permits traversal"
)

var permissionDigits = regexp.MustCompile("^[0-7]{3,4}$")
var byteQuantity = regexp.MustCompile("^([0-9]+(?:\\.[0-9]+)?) *(B|KB|MB|GB|TB|KiB|MiB|GiB|TiB)?$")

func resolverConstraint(rule string, params map[string]any, workspace string) constraintCheck {
	// Resolve the declaration before reading its parameter so unknown rules
	// fail even when the parameter is optional and absent.
	var valid func(string) bool
	path := func(value string) string { return constraintPath(value, workspace) }
	switch rule {
	case shellPathRule, shellPathsRule, shellListedPathRule:
		valid = func(value string) bool { return !strings.ContainsAny(value, ";|&<>$\x60(){}\\!#*?[]\r\n") }
	case traversePathRule, traversePathsRule:
		valid = func(value string) bool {
			for _, component := range strings.Split(filepath.ToSlash(value), "/") {
				if component == ".." {
					return false
				}
			}
			return true
		}
	case "no path may be the current working directory or any ancestor of working_dir":
		valid = func(value string) bool { return !containsPath(path(value), path(workspace)) }
	case "must match /^[0-7]{3,4}$/":
		valid = permissionDigits.MatchString
	case encodingRule:
		valid = func(value string) bool {
			if !utf8.ValidString(value) {
				return false
			}
			switch params["encoding"] {
			case "ascii":
				return strings.IndexFunc(value, func(r rune) bool { return r > 127 }) < 0
			case "latin_1":
				return strings.IndexFunc(value, func(r rune) bool { return r > 255 }) < 0
			case "utf_8", "utf_16":
				return true
			default:
				return false
			}
		}
	case "no nested quantifiers; pattern length <= 256 chars":
		valid = func(value string) bool {
			return utf8.RuneCountInString(value) <= 256 && boundedPattern(value, syntax.POSIX)
		}
	case "when pattern_type is perl, no nested quantifiers and no recursive subpatterns":
		valid = func(value string) bool {
			return params["pattern_type"] != "perl" ||
				utf8.RuneCountInString(value) <= 1024 && boundedPattern(pcrePatternForComplexity(value), syntax.Perl)
		}
	case "pattern length <= 1024 characters":
		valid = func(value string) bool { return utf8.RuneCountInString(value) <= 1024 }
	case "must be a valid glob pattern with no shell metacharacters beyond [, ], *, ?":
		valid = func(value string) bool {
			_, err := filepath.Match(value, "")
			return err == nil && !strings.ContainsAny(value, ";|&<>$\x60(){}\\!#\r\n")
		}
	case "stat(path).type must be S_IFREG (regular file)":
		valid = func(value string) bool {
			info, err := os.Stat(path(value))
			return err == nil && info.Mode().IsRegular()
		}
	case "stat(path).size must be <= max_size":
		valid = func(value string) bool {
			info, err := os.Stat(path(value))
			limit := parseByteLimit(params["max_size"])
			return err == nil && limit >= 0 && info.Size() <= limit
		}
	case "must canonicalize and be a git working tree root":
		valid = func(value string) bool {
			repo := path(value)
			root, err := constraintGit(repo, "rev-parse", "--show-toplevel")
			return err == nil && path(root) == repo
		}
	case "all paths must canonicalize within repository_path":
		valid = func(value string) bool {
			repo, ok := params["repository_path"].(string)
			if !ok || repo == "" {
				return false
			}
			root := path(repo)
			target := constraintPath(value, root)
			return root != target && containsPath(root, target)
		}
	case "non-empty; max 8192 characters; no trailing whitespace per line":
		valid = func(value string) bool {
			if strings.TrimSpace(value) == "" || utf8.RuneCountInString(value) > 8192 {
				return false
			}
			for _, line := range strings.Split(value, "\n") {
				if strings.TrimRightFunc(line, unicode.IsSpace) != line {
					return false
				}
			}
			return true
		}
	case "no rebase, merge, cherry-pick, or bisect in progress":
		valid = func(value string) bool {
			repo := path(value)
			for _, marker := range []string{"rebase-merge", "rebase-apply", "MERGE_HEAD", "CHERRY_PICK_HEAD", "BISECT_START", "sequencer"} {
				location, err := constraintGit(repo, "rev-parse", "--git-path", marker)
				if err != nil {
					return false
				}
				if _, err := os.Lstat(constraintPath(location, repo)); !os.IsNotExist(err) {
					return false
				}
			}
			return true
		}
	case "HEAD must not be detached":
		valid = func(value string) bool {
			_, err := constraintGit(path(value), "symbolic-ref", "--quiet", "HEAD")
			return err == nil
		}
	default:
		return nil
	}
	return func(value string) error {
		if !valid(value) {
			return fmt.Errorf("violates constraint %q", rule)
		}
		return nil
	}
}

func boundedPattern(value string, flags syntax.Flags) bool {
	pattern, err := syntax.Parse(value, flags)
	if err != nil {
		return false
	}
	var check func(*syntax.Regexp, bool) bool
	check = func(node *syntax.Regexp, repeated bool) bool {
		switch node.Op {
		case syntax.OpStar, syntax.OpPlus, syntax.OpQuest, syntax.OpRepeat:
			if repeated {
				return false
			}
			repeated = true
		}
		for _, child := range node.Sub {
			if !check(child, repeated) {
				return false
			}
		}
		return true
	}
	return check(pattern, false)
}

// pcrePatternForComplexity represents lookarounds and atomic groups as groups
// for the complexity check. Their contents remain in the AST.
// The original pattern goes to the selected tool for PCRE syntax checking.
func pcrePatternForComplexity(pattern string) string {
	var projected strings.Builder
	var quoted, inClass bool
scan:
	for i := 0; i < len(pattern); {
		switch {
		case quoted:
			if strings.HasPrefix(pattern[i:], "\\E") {
				projected.WriteString("\\E")
				i += 2
				quoted = false
				continue
			}
		case pattern[i] == '\\' && i+1 < len(pattern):
			quoted = !inClass && pattern[i+1] == 'Q'
			projected.WriteString(pattern[i : i+2])
			i += 2
			continue
		case inClass:
			if strings.HasPrefix(pattern[i:], "[:") {
				if end := strings.Index(pattern[i+2:], ":]"); end >= 0 {
					end += i + 4
					projected.WriteString(pattern[i:end])
					i = end
					continue
				}
			}
			inClass = pattern[i] != ']'
		case pattern[i] == '[':
			inClass = true
			end := i + 1
			if end < len(pattern) && pattern[end] == '^' {
				end++
			}
			if end < len(pattern) && pattern[end] == ']' {
				end++
			}
			projected.WriteString(pattern[i:end])
			i = end
			continue
		case pattern[i] == '(':
			for _, opener := range []string{"(?<=", "(?<!", "(?=", "(?!", "(?>"} {
				if strings.HasPrefix(pattern[i:], opener) {
					// Keep a capturing group so the syntax simplifier can't
					// discard the boundary while analyzing repetition.
					projected.WriteByte('(')
					i += len(opener)
					continue scan
				}
			}
		}
		projected.WriteByte(pattern[i])
		i++
	}
	return projected.String()
}

func parseByteLimit(value any) int64 {
	parts := byteQuantity.FindStringSubmatch(fmt.Sprint(value))
	if parts == nil {
		return -1
	}
	n, err := strconv.ParseFloat(parts[1], 64)
	if err != nil {
		return -1
	}
	switch parts[2] {
	case "KB", "MB", "GB", "TB":
		n *= math.Pow(1000, float64(strings.Index("KMGT", parts[2][:1])+1))
	case "KiB", "MiB", "GiB", "TiB":
		n *= math.Pow(1024, float64(strings.Index("KMGT", parts[2][:1])+1))
	}
	if n >= float64(math.MaxInt64) {
		return -1
	}
	return int64(n)
}

func constraintPath(value, base string) string {
	if !filepath.IsAbs(value) {
		value = filepath.Join(base, value)
	}
	value, _ = filepath.Abs(value)
	if resolved, err := filepath.EvalSymlinks(value); err == nil {
		return resolved
	}
	if parent := filepath.Dir(value); parent != value {
		return filepath.Join(constraintPath(parent, ""), filepath.Base(value))
	}
	return value
}

func containsPath(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func constraintGit(repo string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append(append(gitsecurity.ConfigArgs(), "-C", repo), args...)...)
	for _, variable := range os.Environ() {
		if !strings.HasPrefix(variable, "GIT_") {
			cmd.Env = append(cmd.Env, variable)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_OPTIONAL_LOCKS=0")
	out, err := cmd.Output()
	return strings.TrimSuffix(string(out), "\n"), err
}

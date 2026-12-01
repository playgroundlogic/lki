package resolver

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Version constraints, Chapter 8.4.1. A constraint names its tool and
// then gives one of these forms:
//
//	tool x.y.z          exactly that version
//	tool x.y            any patch version of x.y
//	tool x.x            any minor.patch of x (also x.y.x: any patch of x.y)
//	tool >= x.y.z       also <=, >, <
//	tool a.b.c - x.y.z  inclusive range; a shorter upper bound covers
//	                    everything under it (8.0 - 8.4 includes 8.4.9)
//	tool ~> x.y.z       x.y.z or later, below x.(y+1).0
//	tool ^x.y.z         x.y.z or later, below (x+1).0.0
//
// Missing version parts read as zero in comparisons.

// Version is a major.minor.patch triple.
type Version [3]int

func (v Version) String() string { return fmt.Sprintf("%d.%d.%d", v[0], v[1], v[2]) }

func (v Version) compare(o Version) int {
	for i := range v {
		if v[i] != o[i] {
			if v[i] < o[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

// prefixCompare compares only the first n parts.
func (v Version) prefixCompare(o Version, n int) int {
	var a, b Version
	copy(a[:n], v[:n])
	copy(b[:n], o[:n])
	return a.compare(b)
}

// parseVersion reads "x", "x.y" or "x.y.z" and reports how many parts
// were given.
func parseVersion(s string) (Version, int, error) {
	parts := strings.Split(s, ".")
	if len(parts) > 3 {
		return Version{}, 0, fmt.Errorf("%q is not a version (more than three parts)", s)
	}
	var v Version
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return Version{}, 0, fmt.Errorf("%q is not a version", s)
		}
		v[i] = n
	}
	return v, len(parts), nil
}

// Constraint is one parsed Chapter 8.4.1 constraint.
type Constraint struct {
	Text string // as written
	op   string // "=", ">=", "<=", ">", "<", "range", "~>", "^"
	lo   Version
	hi   Version
	n    int // parts given for "=" (prefix match) and the range's upper bound
}

// ParseConstraint parses text as a constraint on tool. A constraint
// naming a different tool, or not in a Chapter 8.4.1 form, is an error.
func ParseConstraint(tool, text string) (Constraint, error) {
	c := Constraint{Text: text}
	rest, ok := strings.CutPrefix(strings.TrimSpace(text), tool+" ")
	if !ok {
		return c, fmt.Errorf("constraint %q does not start with the tool name %q", text, tool)
	}
	rest = strings.TrimSpace(rest)

	if lo, hi, isRange := strings.Cut(rest, " - "); isRange {
		var err error
		if c.lo, _, err = parseVersion(strings.TrimSpace(lo)); err != nil {
			return c, fmt.Errorf("constraint %q: %w", text, err)
		}
		if c.hi, c.n, err = parseVersion(strings.TrimSpace(hi)); err != nil {
			return c, fmt.Errorf("constraint %q: %w", text, err)
		}
		c.op = "range"
		return c, nil
	}

	for _, op := range []string{">=", "<=", "~>", ">", "<", "^"} {
		if v, ok := strings.CutPrefix(rest, op); ok {
			ver, n, err := parseVersion(strings.TrimSpace(v))
			if err != nil {
				return c, fmt.Errorf("constraint %q: %w", text, err)
			}
			c.op, c.lo = op, ver
			if op == "~>" {
				if n == 3 {
					c.hi = Version{ver[0], ver[1] + 1, 0}
				} else {
					c.hi = Version{ver[0] + 1, 0, 0}
				}
			}
			if op == "^" {
				c.hi = Version{ver[0] + 1, 0, 0}
			}
			return c, nil
		}
	}

	// Exact or wildcard: "8.7.1", "8.4", "7.x", "8.4.x".
	v := strings.TrimSuffix(strings.TrimSuffix(rest, ".x"), ".x")
	ver, n, err := parseVersion(v)
	if err != nil {
		return c, fmt.Errorf("constraint %q: %w", text, err)
	}
	c.op, c.lo, c.n = "=", ver, n
	return c, nil
}

// Matches reports whether v satisfies the constraint.
func (c Constraint) Matches(v Version) bool {
	switch c.op {
	case "=":
		return v.prefixCompare(c.lo, c.n) == 0
	case ">=":
		return v.compare(c.lo) >= 0
	case "<=":
		return v.compare(c.lo) <= 0
	case ">":
		return v.compare(c.lo) > 0
	case "<":
		return v.compare(c.lo) < 0
	case "range":
		return v.compare(c.lo) >= 0 && v.prefixCompare(c.hi, c.n) <= 0
	case "~>", "^":
		return v.compare(c.lo) >= 0 && v.compare(c.hi) < 0
	}
	return false
}

// versionPattern finds the first dotted number that stands alone, so
// "darwin25.0" inside a platform string isn't read as a version.
var versionPattern = regexp.MustCompile(`(?:^|[^\w.])(\d+\.\d+(?:\.\d+)?)`)

// extractVersion finds the tool version in a `--version` line such as
// "git version 2.50.1 (Apple Git-155)" or "curl 8.7.1 (x86_64-apple-darwin25.0)".
func extractVersion(line string) (Version, bool) {
	m := versionPattern.FindStringSubmatch(line)
	if m == nil {
		return Version{}, false
	}
	v, _, err := parseVersion(m[1])
	return v, err == nil
}

var versionCache sync.Map // tool path → first line of `<tool> --version`

// probeToolVersion runs `<tool> --version` once per tool path and returns
// the first line of its output, or "" when the tool has no such flag (BSD
// cat, rm and ls don't).
func probeToolVersion(toolPath string) string {
	if v, ok := versionCache.Load(toolPath); ok {
		return v.(string)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, toolPath, "--version")
	cmd.Env = DefaultEnv
	line := ""
	if out, err := cmd.Output(); err == nil {
		line, _, _ = strings.Cut(strings.TrimSpace(string(out)), "\n")
	}
	versionCache.Store(toolPath, line)
	return line
}

// checkVersion applies an implementation's requires and tested_against to
// the probed version line. reject is non-empty when requires rules the
// implementation out; warnings note what couldn't be verified.
func checkVersion(tool, requires string, tested []string, versionLine string) (reject string, warnings []string) {
	v, haveVersion := extractVersion(versionLine)

	if requires != "" {
		c, err := ParseConstraint(tool, requires)
		switch {
		case err != nil:
			warnings = append(warnings, fmt.Sprintf("requires not checked: %v", err))
		case !haveVersion:
			warnings = append(warnings, fmt.Sprintf("requires %q not checked: %s reports no version", requires, tool))
		case !c.Matches(v):
			return fmt.Sprintf("requires %q, found %s", requires, v), nil
		}
	}

	if len(tested) == 0 {
		return "", warnings
	}
	var parsed []Constraint
	for _, t := range tested {
		if c, err := ParseConstraint(tool, t); err == nil {
			parsed = append(parsed, c)
		}
	}
	switch {
	case len(parsed) == 0:
		warnings = append(warnings, fmt.Sprintf("tested_against has no constraint on %s in Chapter 8.4.1 form; untested", tool))
	case !haveVersion:
		warnings = append(warnings, fmt.Sprintf("untested: %s reports no version", tool))
	default:
		for _, c := range parsed {
			if c.Matches(v) {
				return "", warnings
			}
		}
		warnings = append(warnings, fmt.Sprintf("untested for %s %s (tested_against: %s)", tool, v, strings.Join(tested, ", ")))
	}
	return "", warnings
}

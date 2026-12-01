package flightplan

import (
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ValidationError is a collection of validation failures.
type ValidationError struct {
	Issues []ValidationIssue
}

func (e *ValidationError) Error() string {
	if len(e.Issues) == 1 {
		return e.Issues[0].String()
	}
	msgs := make([]string, len(e.Issues))
	for i, iss := range e.Issues {
		msgs[i] = iss.String()
	}
	return fmt.Sprintf("%d validation errors:\n  %s", len(e.Issues), strings.Join(msgs, "\n  "))
}

// HasErrors reports whether any issue is an error (not just a warning).
func (e *ValidationError) HasErrors() bool {
	for _, iss := range e.Issues {
		if iss.Severity == ValidationSeverityError {
			return true
		}
	}
	return false
}

// Severity of a validation issue.
type ValidationSeverity int

const (
	ValidationSeverityError ValidationSeverity = iota
	ValidationSeverityWarning
)

// ValidationIssue is one validation finding.
type ValidationIssue struct {
	Severity ValidationSeverity
	Field    string // YAML path, e.g. "scope.git.push"
	Message  string
}

func (i ValidationIssue) String() string {
	level := "error"
	if i.Severity == ValidationSeverityWarning {
		level = "warning"
	}
	if i.Field != "" {
		return fmt.Sprintf("%s [%s]: %s", level, i.Field, i.Message)
	}
	return fmt.Sprintf("%s: %s", level, i.Message)
}

func errIssue(field, msg string) ValidationIssue {
	return ValidationIssue{Severity: ValidationSeverityError, Field: field, Message: msg}
}

func warnIssue(field, msg string) ValidationIssue {
	return ValidationIssue{Severity: ValidationSeverityWarning, Field: field, Message: msg}
}

// Validate validates a parsed FlightPlan, returning a ValidationError if any
// check fails. A nil return means all checks passed (including no warnings).
// Warnings-only produces a non-nil ValidationError with HasErrors() == false;
// callers with --strict can treat that as a failure.
//
// Validation rules: format/flight-plan/v0.1/FLIGHT_PLAN_FORMAT.md §validation-rules
func Validate(fp *FlightPlan) error { return validate(fp, false) }

// ValidateGuard validates a guard plan: a flight plan's scope and falconer
// (and optionally bird) with no quarry, budget or recall, for an always-on
// guard-mode session (#56). The scope, coherence and reference rules are
// the same as for a cast.
func ValidateGuard(fp *FlightPlan) error { return validate(fp, true) }

func validate(fp *FlightPlan, guard bool) error {
	var issues []ValidationIssue

	// ── Schema validation ──────────────────────────────────────────────────────

	// Required top-level fields
	if guard {
		if fp.Quarry != "" {
			issues = append(issues, errIssue("quarry", "a guard plan has no quarry: it guards a session rather than running a cast; remove quarry or compile without --guard"))
		}
		if fp.Budget != (Budget{}) {
			issues = append(issues, errIssue("budget", "a guard plan has no budget: guard sessions don't end on limits; remove budget or compile without --guard"))
		}
		if recallDeclared(fp.Recall) {
			issues = append(issues, errIssue("recall", "a guard plan has no recall: guard sessions are never recalled; remove recall or compile without --guard"))
		}
	} else {
		if fp.Quarry == "" {
			issues = append(issues, errIssue("quarry", "quarry is required"))
		}
		if fp.Bird == "" {
			issues = append(issues, errIssue("bird", "bird is required"))
		}
	}
	if fp.Falconer == "" {
		issues = append(issues, errIssue("falconer", "falconer is required"))
	}

	// Scope is required and must declare something useful
	if fp.Scope.Workspace == "" && fp.Scope.Git == nil && fp.Scope.Network == nil &&
		fp.Scope.Process == nil && len(fp.Scope.StateMutations) == 0 {
		issues = append(issues, errIssue("scope", "scope must declare at least one permitted resource (workspace, git, network, or process)"))
	}

	// Workspace and repository paths must be absolute once resolved
	// (LoadFile resolves relative paths against the plan's directory).
	if fp.Scope.Workspace != "" && !filepath.IsAbs(fp.Scope.Workspace) {
		issues = append(issues, errIssue("scope.workspace",
			fmt.Sprintf("workspace %q is relative; load the plan from a file (relative paths resolve against its directory) or pass an absolute path", fp.Scope.Workspace)))
	}
	if fp.Scope.Git != nil && fp.Scope.Git.Repo != "" && !filepath.IsAbs(fp.Scope.Git.Repo) {
		issues = append(issues, errIssue("scope.git.repo",
			fmt.Sprintf("git.repo %q is relative; load the plan from a file or pass an absolute path", fp.Scope.Git.Repo)))
	}

	// Workspace mode
	switch fp.Scope.Mode {
	case "", "read_write":
	case "read_only":
		if fp.Scope.Git != nil {
			issues = append(issues, errIssue("scope.mode",
				"a read_only cast can't declare scope.git: a commit writes the repository; remove scope.git or use read_write"))
		}
	default:
		issues = append(issues, errIssue("scope.mode",
			fmt.Sprintf("mode must be read_only or read_write, got %q", fp.Scope.Mode)))
	}

	// Version defaults
	if fp.FlightPlanVersion == "" {
		issues = append(issues, warnIssue("flight_plan_version", "flight_plan_version not declared; defaulting to 0.1"))
	}
	if fp.RequiresLKIVersion == "" {
		issues = append(issues, warnIssue("requires_lki_version", "requires_lki_version not declared; defaulting to 0.2"))
	}

	// ── Budget validation ──────────────────────────────────────────────────────

	if fp.Budget.Duration != "" {
		if _, err := ParseDuration(fp.Budget.Duration); err != nil {
			issues = append(issues, errIssue("budget.duration", fmt.Sprintf("cannot parse duration %q: %v", fp.Budget.Duration, err)))
		}
	}
	if fp.Budget.Tokens != "" {
		if _, _, err := ParseTokenBudget(fp.Budget.Tokens); err != nil {
			issues = append(issues, errIssue("budget.tokens", fmt.Sprintf("cannot parse tokens %q: %v", fp.Budget.Tokens, err)))
		}
	}
	if fp.Budget.Cost != "" {
		if _, err := ParseCurrency(fp.Budget.Cost); err != nil {
			issues = append(issues, errIssue("budget.cost", fmt.Sprintf("cannot parse cost %q: %v", fp.Budget.Cost, err)))
		}
	}
	if fp.Budget.Stoops < 0 {
		issues = append(issues, errIssue("budget.stoops", "stoops must be a non-negative integer"))
	}

	// ── Recall validation ──────────────────────────────────────────────────────

	if !guard {
		issues = append(issues, validateRecall(fp)...)
	}

	// ── Coherence validation ───────────────────────────────────────────────────

	// git.push: true requires a network permit covering the git remote
	issues = append(issues, validateGitPush(fp)...)

	// network.outbound.permit should not allow loopback/link-local without opt-in
	if fp.Scope.Network != nil && fp.Scope.Network.Outbound != nil {
		for i, p := range fp.Scope.Network.Outbound.Permit {
			loc := fmt.Sprintf("scope.network.outbound.permit[%d]", i)
			if isLoopbackHost(p.Host) {
				issues = append(issues, warnIssue(loc, fmt.Sprintf("permit for loopback host %q is unusual; verify this is intentional", p.Host)))
			}
			if isLinkLocalHost(p.Host) {
				issues = append(issues, warnIssue(loc, fmt.Sprintf("permit for link-local host %q is unusual; verify this is intentional", p.Host)))
			}
		}
		if fp.Scope.Network.Outbound.Default == "permit_all" {
			issues = append(issues, warnIssue("scope.network.outbound.default", "permit_all is permissive; recommended only for development flight plans"))
		}
	}

	// ── Reference validation ───────────────────────────────────────────────────

	issues = append(issues, validateReferences(fp)...)

	if len(issues) == 0 {
		return nil
	}
	return &ValidationError{Issues: issues}
}

// recallDeclared reports whether a flight plan sets any recall field.
func recallDeclared(r Recall) bool {
	a := r.AbortOn
	return len(r.SuccessCriteria) > 0 || a.BudgetExhausted != nil || a.Timeout != nil ||
		a.Explicit != nil || a.ThwartedStoop.Value != "" || len(a.ThwartedStoop.Rules) > 0
}

func validateRecall(fp *FlightPlan) []ValidationIssue {
	var issues []ValidationIssue

	// At least one abort condition must be true (or default to true)
	budgetEx := fp.Recall.AbortOn.BudgetExhausted == nil || *fp.Recall.AbortOn.BudgetExhausted
	timeout := fp.Recall.AbortOn.Timeout == nil || *fp.Recall.AbortOn.Timeout
	explicit := fp.Recall.AbortOn.Explicit == nil || *fp.Recall.AbortOn.Explicit
	ts := fp.Recall.AbortOn.ThwartedStoop
	thwarted := ts.Value != "" || (len(ts.Rules) > 0 && rulesCanAbort(ts.Rules))

	if !budgetEx && !timeout && !explicit && !thwarted {
		issues = append(issues, errIssue("recall.abort_on",
			"at least one abort condition must be declared and true; a cast with no abort conditions runs forever"))
	}

	return issues
}

// ── Unit parsing helpers ──────────────────────────────────────────────────────

// ParseDuration parses a flight plan duration string into a time.Duration.
// Accepts: Go duration strings ("10m", "1h30m", "30s"), ISO 8601 ("PT5M"),
// and positive integers with units (same as Go).
func ParseDuration(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, errors.New("empty duration string")
	}
	// Try Go duration format first
	d, err := time.ParseDuration(s)
	if err == nil {
		if d <= 0 {
			return 0, fmt.Errorf("duration must be positive, got %v", d)
		}
		return d, nil
	}
	// Try ISO 8601 duration: PT5M, PT1H30M, etc.
	if strings.HasPrefix(strings.ToUpper(s), "PT") {
		return parseISO8601Duration(strings.ToUpper(s))
	}
	return 0, fmt.Errorf("cannot parse duration %q: not a valid Go duration (e.g. 10m, 1h30m) or ISO 8601 duration (e.g. PT10M)", s)
}

// parseISO8601Duration handles basic ISO 8601 duration strings (period+time only).
func parseISO8601Duration(s string) (time.Duration, error) {
	// Strip leading PT
	if !strings.HasPrefix(s, "PT") {
		return 0, fmt.Errorf("expected ISO 8601 duration starting with PT")
	}
	rem := s[2:]
	var total time.Duration
	for rem != "" {
		// Find next digit run
		i := 0
		for i < len(rem) && (rem[i] >= '0' && rem[i] <= '9') {
			i++
		}
		if i == 0 {
			return 0, fmt.Errorf("unexpected character %q in ISO 8601 duration", rem[0])
		}
		n, err := strconv.Atoi(rem[:i])
		if err != nil {
			return 0, err
		}
		if i >= len(rem) {
			return 0, fmt.Errorf("expected unit after number in ISO 8601 duration")
		}
		switch rem[i] {
		case 'H':
			total += time.Duration(n) * time.Hour
		case 'M':
			total += time.Duration(n) * time.Minute
		case 'S':
			total += time.Duration(n) * time.Second
		default:
			return 0, fmt.Errorf("unknown ISO 8601 duration unit %q", rem[i])
		}
		rem = rem[i+1:]
	}
	if total <= 0 {
		return 0, fmt.Errorf("ISO 8601 duration must be positive")
	}
	return total, nil
}

// ParseTokenBudget parses a token budget string.
// Returns (tokenCount, centCount, error).
// One of tokenCount or centCount will be non-zero; not both.
//   - Integer (e.g. "10000"): returns (tokenCount, 0, nil)
//   - Currency (e.g. "$1.00", "50¢", "1.50", "2USD"): returns (0, centCount, nil)
func ParseTokenBudget(s string) (tokenCount int64, centCount int64, err error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, 0, errors.New("empty token budget string")
	}
	if s == "unlimited" {
		return -1, 0, nil // sentinel value
	}

	// Try as integer token count
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		if n < 0 {
			return 0, 0, fmt.Errorf("token count must be non-negative, got %d", n)
		}
		return n, 0, nil
	}

	// Try as currency amount
	cents, err := ParseCurrency(s)
	if err != nil {
		return 0, 0, fmt.Errorf("cannot parse token budget %q: not a valid integer count or currency amount", s)
	}
	return 0, cents, nil
}

// ParseCurrency parses a currency string and returns the amount in cents.
// Accepts: "$1.00", "1.00", "50¢", "0.50EUR", "1USD", "150" (cents).
// The default currency is USD.
func ParseCurrency(s string) (int64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, errors.New("empty currency string")
	}

	// Strip leading $
	if strings.HasPrefix(s, "$") {
		s = s[1:]
	}

	// Handle ¢ suffix (cents)
	if strings.HasSuffix(s, "¢") {
		numStr := strings.TrimSpace(s[:len(s)-len("¢")])
		f, err := strconv.ParseFloat(numStr, 64)
		if err != nil {
			return 0, fmt.Errorf("cannot parse cent amount %q", numStr)
		}
		return int64(f), nil
	}

	// Strip trailing currency codes (USD, EUR, GBP, etc.)
	for _, code := range []string{"USD", "EUR", "GBP", "CAD", "AUD"} {
		if strings.HasSuffix(strings.ToUpper(s), code) {
			s = strings.TrimSpace(s[:len(s)-len(code)])
			break
		}
	}

	// Parse as decimal dollar amount
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, fmt.Errorf("cannot parse currency amount %q", s)
	}
	if f < 0 {
		return 0, fmt.Errorf("currency amount must be non-negative, got %v", f)
	}
	// Convert dollars to cents
	return int64(f * 100), nil
}

// DurationToMS converts a time.Duration to milliseconds.
func DurationToMS(d time.Duration) int64 {
	return d.Milliseconds()
}

// ── Host classification ───────────────────────────────────────────────────────

func isLoopbackHost(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1" ||
		strings.HasSuffix(host, ".localhost")
}

func isLinkLocalHost(host string) bool {
	return strings.HasPrefix(host, "169.254.") || host == "fe80::1"
}

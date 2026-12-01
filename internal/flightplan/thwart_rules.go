package flightplan

import (
	"fmt"
	"strings"
)

// ThwartRule decides whether a thwarted stoop recalls the cast.
//
// Match names the Cedar action of a denied request: an exact action
// ("Filesystem::Write"), a category prefix ("Network::*"), or "*" for any.
// Then is "abort" (recall the cast) or "continue" (record the thwart and
// let the agent go on). Rules are checked in order; the first rule that
// matches any of the stoop's denied actions decides. A thwart no rule
// matches aborts, so an unanticipated denial still stops the cast.
type ThwartRule struct {
	Match string `yaml:"match" json:"match"`
	Then  string `yaml:"then"  json:"then"`
}

// Thwart rule outcomes.
const (
	ThwartAbort    = "abort"
	ThwartContinue = "continue"
)

// Validate reports a malformed rule.
func (r ThwartRule) Validate() error {
	if r.Then != ThwartAbort && r.Then != ThwartContinue {
		return fmt.Errorf("then must be %q or %q, got %q", ThwartAbort, ThwartContinue, r.Then)
	}
	m := r.Match
	switch {
	case m == "*":
		return nil
	case m == "":
		return fmt.Errorf("match is required")
	case strings.ContainsAny(m, " \t\"'"):
		return fmt.Errorf("match %q must be a Cedar action name such as Network::Outbound or Network::*", m)
	case strings.HasSuffix(m, "::*"):
		if strings.TrimSuffix(m, "::*") == "" || strings.Contains(strings.TrimSuffix(m, "::*"), "*") {
			return fmt.Errorf("match %q: only a trailing ::* wildcard is allowed", m)
		}
		return nil
	case strings.Contains(m, "*"):
		return fmt.Errorf("match %q: only a trailing ::* wildcard is allowed", m)
	case !strings.Contains(m, "::"):
		return fmt.Errorf("match %q must be a Cedar action name such as Filesystem::Write", m)
	}
	return nil
}

// matches reports whether the rule covers the action (e.g. "Network::Outbound").
func (r ThwartRule) matches(action string) bool {
	switch {
	case r.Match == "*":
		return true
	case strings.HasSuffix(r.Match, "::*"):
		return strings.HasPrefix(action, strings.TrimSuffix(r.Match, "*"))
	}
	return action == r.Match
}

// DecideThwart returns ThwartAbort or ThwartContinue for a thwarted stoop
// whose denied Cedar actions are given (bare names such as
// "Filesystem::Write"). With no matching rule, it returns ThwartAbort.
func DecideThwart(rules []ThwartRule, deniedActions []string) string {
	for _, r := range rules {
		for _, a := range deniedActions {
			if r.matches(a) {
				return r.Then
			}
		}
	}
	return ThwartAbort
}

// rulesCanAbort reports whether some thwart would recall the cast: a rule
// says abort, or no catch-all rule shadows the default abort.
func rulesCanAbort(rules []ThwartRule) bool {
	for _, r := range rules {
		if r.Then == ThwartAbort {
			return true
		}
		if r.Match == "*" {
			return false
		}
	}
	return true
}

// ThwartRulesFrom converts a cast plan's abort_on_thwarted_stoop value to
// rules. It accepts the typed slice the compiler produces and the generic
// form a YAML or JSON cast plan decodes to. ok is false when v is not a
// rule list.
func ThwartRulesFrom(v any) (rules []ThwartRule, ok bool) {
	switch t := v.(type) {
	case []ThwartRule:
		return t, true
	case []any:
		for _, item := range t {
			m, isMap := item.(map[string]any)
			if !isMap {
				return nil, false
			}
			match, _ := m["match"].(string)
			then, _ := m["then"].(string)
			rules = append(rules, ThwartRule{Match: match, Then: then})
		}
		return rules, true
	}
	return nil, false
}

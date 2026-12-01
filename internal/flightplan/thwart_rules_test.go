package flightplan_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/playgroundlogic/lki/internal/flightplan"
)

// Tests for #60: thwarted_stoop rule lists.

func TestDecideThwart(t *testing.T) {
	rules := []flightplan.ThwartRule{
		{Match: "Network::*", Then: "abort"},
		{Match: "Filesystem::Write", Then: "continue"},
	}
	for _, c := range []struct {
		denied []string
		want   string
	}{
		{[]string{"Network::Outbound"}, "abort"},
		{[]string{"Filesystem::Write"}, "continue"},
		{[]string{"Filesystem::Delete"}, "abort"}, // no rule matches: abort
		{nil, "abort"},
		{[]string{"Filesystem::Write", "Network::Outbound"}, "abort"}, // first rule wins
	} {
		if got := flightplan.DecideThwart(rules, c.denied); got != c.want {
			t.Errorf("DecideThwart(%v) = %s, want %s", c.denied, got, c.want)
		}
	}
	if got := flightplan.DecideThwart([]flightplan.ThwartRule{{Match: "*", Then: "continue"}}, []string{"Process::Spawn"}); got != "continue" {
		t.Errorf("catch-all continue = %s", got)
	}
}

func planWithThwart(thwart string) string {
	base, _ := os.ReadFile(filepath.Join("..", "..", "cmd", "flightplan-compile", "testdata", "example1_json_to_yaml.yaml"))
	s := string(base)
	i := strings.Index(s, "    thwarted_stoop:")
	j := strings.Index(s[i:], "\n") + i
	return s[:i] + "    thwarted_stoop:" + thwart + s[j:]
}

func TestThwartRules_ParseAndCompile(t *testing.T) {
	src := planWithThwart(`
      - match: "Network::*"
        then: abort
      - match: "Filesystem::*"
        then: continue`)
	fp, err := flightplan.ParseBytes([]byte(src), "rules.yaml")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if got := fp.Recall.AbortOn.ThwartedStoop.Rules; len(got) != 2 || got[0].Match != "Network::*" || got[1].Then != "continue" {
		t.Fatalf("rules = %+v", got)
	}
}

func TestThwartRules_MalformedFailCompilation(t *testing.T) {
	for name, thwart := range map[string]string{
		"string item":   "\n      - network",
		"missing then":  "\n      - match: \"Network::*\"",
		"bad then":      "\n      - match: \"Network::*\"\n        then: warn",
		"unknown key":   "\n      - match: \"Network::*\"\n        then: abort\n        severity: high",
		"bad wildcard":  "\n      - match: \"Net*\"\n        then: abort",
		"not an action": "\n      - match: network\n        then: abort",
		"empty list":    " []",
	} {
		if _, err := flightplan.ParseBytes([]byte(planWithThwart(thwart)), "bad.yaml"); err == nil {
			t.Errorf("%s: malformed rule accepted", name)
		}
	}
}

func TestThwartRules_ContinueOnlyIsNoAbortCondition(t *testing.T) {
	src := planWithThwart("\n      - match: \"*\"\n        then: continue")
	src = strings.Replace(src, "    budget_exhausted: true\n    timeout: true", "    budget_exhausted: false\n    timeout: false\n    explicit: false", 1)
	fp, err := flightplan.ParseBytes([]byte(src), "never.yaml")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if err := flightplan.Validate(fp); err == nil || !strings.Contains(err.Error(), "at least one abort condition") {
		t.Errorf("a plan whose only thwart rule is a catch-all continue passed the abort-condition check: %v", err)
	}
}

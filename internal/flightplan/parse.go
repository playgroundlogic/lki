package flightplan

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// SupportedFlightPlanVersions lists accepted flight_plan_version values.
var SupportedFlightPlanVersions = []string{"0.1"}

// SupportedLKIVersions lists accepted requires_lki_version values.
var SupportedLKIVersions = []string{"0.2"}

// DefaultLKIVersion is the LKI format a flight plan compiles against when
// it doesn't declare requires_lki_version (flight plan format v0.1).
const DefaultLKIVersion = "0.2"

// ParseError is returned when a flight plan file cannot be parsed.
type ParseError struct {
	Path    string
	Message string
	Wrapped error
}

func (e *ParseError) Error() string {
	if e.Path != "" {
		return fmt.Sprintf("parse %s: %s", e.Path, e.Message)
	}
	return e.Message
}

func (e *ParseError) Unwrap() error { return e.Wrapped }

// ErrUnsupportedFlightPlanVersion is returned when flight_plan_version is not recognized.
var ErrUnsupportedFlightPlanVersion = errors.New("unsupported flight_plan_version")

// ErrUnsupportedLKIVersion is returned when requires_lki_version is not recognized.
var ErrUnsupportedLKIVersion = errors.New("unsupported requires_lki_version")

// LoadFile parses a single flight plan YAML file.
// Returns a ParseError for I/O or YAML failures, ErrUnsupportedFlightPlanVersion
// or ErrUnsupportedLKIVersion for version mismatches.
func LoadFile(path string) (*FlightPlan, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, &ParseError{Path: path, Message: fmt.Sprintf("read: %v", err), Wrapped: err}
	}
	fp, err := ParseBytes(data, path)
	if err != nil {
		return nil, err
	}
	base, err := filepath.Abs(filepath.Dir(path))
	if err != nil {
		return nil, &ParseError{Path: path, Message: fmt.Sprintf("resolve plan directory: %v", err), Wrapped: err}
	}
	fp.ResolvePaths(base)
	return fp, nil
}

// ResolvePaths makes a relative scope.workspace and scope.git.repo
// absolute against base, normally the flight plan file's directory.
func (fp *FlightPlan) ResolvePaths(base string) {
	resolve := func(p string) string {
		if p == "" || filepath.IsAbs(p) {
			return p
		}
		return filepath.Join(base, p)
	}
	fp.Scope.Workspace = resolve(fp.Scope.Workspace)
	if fp.Scope.Git != nil {
		fp.Scope.Git.Repo = resolve(fp.Scope.Git.Repo)
	}
}

// OverrideWorkspace replaces scope.workspace with dir (made absolute).
// When scope.git.repo named the old workspace, it moves with it.
func (fp *FlightPlan) OverrideWorkspace(dir string) error {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	old := fp.Scope.Workspace
	fp.Scope.Workspace = abs
	fp.WorkspaceOverride = abs
	if fp.Scope.Git != nil && (fp.Scope.Git.Repo == old || fp.Scope.Git.Repo == "") {
		fp.Scope.Git.Repo = abs
	}
	return nil
}

// ParseBytes parses flight plan content from a byte slice.
// path is used only for error messages; it may be empty.
func ParseBytes(data []byte, path string) (*FlightPlan, error) {
	// Use a raw node for the network field which may be the string "deny"
	// or a nested NetworkScope object.
	var raw rawFlightPlan
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil, &ParseError{Path: path, Message: fmt.Sprintf("yaml: %v", err), Wrapped: err}
	}

	fp, err := raw.toFlightPlan(path)
	if err != nil {
		return nil, err
	}

	// Compute and store SHA256 of the raw bytes for provenance.
	h := sha256.Sum256(data)
	planSHA256[fp] = fmt.Sprintf("%x", h)
	return fp, nil
}

// planSHA256 maps FlightPlan pointers to their source file's SHA256.
// Using a map avoids adding an unexported field to the public YAML type.
var planSHA256 = map[*FlightPlan]string{}

// SHA256 returns the hex SHA256 of the flight plan's raw YAML bytes.
// Returns empty string if the plan was not loaded from bytes.
func (fp *FlightPlan) SHA256() string {
	return planSHA256[fp]
}

// rawFlightPlan is the intermediate unmarshal target that handles
// polymorphic fields before conversion to FlightPlan.
type rawFlightPlan struct {
	FlightPlanVersion  string    `yaml:"flight_plan_version"`
	RequiresLKIVersion string    `yaml:"requires_lki_version"`
	Quarry             string    `yaml:"quarry"`
	Bird               string    `yaml:"bird"`
	Falconer           string    `yaml:"falconer"`
	Scope              rawScope  `yaml:"scope"`
	Budget             Budget    `yaml:"budget"`
	Recall             rawRecall `yaml:"recall"`
	Metadata           *Metadata `yaml:"metadata,omitempty"`
}

type rawScope struct {
	Workspace      string               `yaml:"workspace,omitempty"`
	Mode           string               `yaml:"mode,omitempty"`
	Git            *GitScope            `yaml:"git,omitempty"`
	Network        yaml.Node            `yaml:"network,omitempty"` // string "deny" or NetworkScope
	Process        *ProcessScope        `yaml:"process,omitempty"`
	StateMutations []StateMutationScope `yaml:"state_mutations,omitempty"`
}

type rawRecall struct {
	SuccessCriteria []string   `yaml:"success_criteria,omitempty"`
	AbortOn         rawAbortOn `yaml:"abort_on"`
}

type rawAbortOn struct {
	ThwartedStoop   yaml.Node `yaml:"thwarted_stoop,omitempty"` // string or list
	BudgetExhausted *bool     `yaml:"budget_exhausted,omitempty"`
	Timeout         *bool     `yaml:"timeout,omitempty"`
	Explicit        *bool     `yaml:"explicit,omitempty"`
}

func (r *rawFlightPlan) toFlightPlan(path string) (*FlightPlan, error) {
	fp := &FlightPlan{
		FlightPlanVersion:  r.FlightPlanVersion,
		RequiresLKIVersion: r.RequiresLKIVersion,
		Quarry:             r.Quarry,
		Bird:               r.Bird,
		Falconer:           r.Falconer,
		Budget:             r.Budget,
		Metadata:           r.Metadata,
		Path:               path,
	}

	// Check supported versions
	if fp.FlightPlanVersion != "" && !contains(SupportedFlightPlanVersions, fp.FlightPlanVersion) {
		return nil, &ParseError{
			Path:    path,
			Message: fmt.Sprintf("%v: %s", ErrUnsupportedFlightPlanVersion, fp.FlightPlanVersion),
			Wrapped: ErrUnsupportedFlightPlanVersion,
		}
	}
	if fp.RequiresLKIVersion != "" && !contains(SupportedLKIVersions, fp.RequiresLKIVersion) {
		return nil, &ParseError{
			Path:    path,
			Message: fmt.Sprintf("%v: %s", ErrUnsupportedLKIVersion, fp.RequiresLKIVersion),
			Wrapped: ErrUnsupportedLKIVersion,
		}
	}

	// Parse scope.network — may be string "deny" or a NetworkScope object
	if err := parseNetworkScope(&r.Scope.Network, &fp.Scope); err != nil {
		return nil, &ParseError{Path: path, Message: fmt.Sprintf("scope.network: %v", err), Wrapped: err}
	}
	fp.Scope.Workspace = r.Scope.Workspace
	fp.Scope.Mode = r.Scope.Mode
	fp.Scope.Git = r.Scope.Git
	fp.Scope.Process = r.Scope.Process
	fp.Scope.StateMutations = r.Scope.StateMutations

	// Parse recall
	recall, err := parseRecall(&r.Recall)
	if err != nil {
		return nil, &ParseError{Path: path, Message: fmt.Sprintf("recall: %v", err), Wrapped: err}
	}
	fp.Recall = *recall

	return fp, nil
}

// parseNetworkScope decodes a yaml.Node that may be the string "deny"
// or a NetworkScope mapping.
func parseNetworkScope(node *yaml.Node, scope *Scope) error {
	if node == nil || node.Kind == 0 {
		// Absent: default deny
		scope.Network = nil
		return nil
	}
	if node.Kind == yaml.ScalarNode {
		val := strings.TrimSpace(node.Value)
		if val == "deny" {
			scope.Network = nil // explicit deny same as absent
			return nil
		}
		return fmt.Errorf("expected \"deny\" or a network scope mapping, got %q", val)
	}
	if node.Kind == yaml.MappingNode {
		var ns NetworkScope
		if err := node.Decode(&ns); err != nil {
			return err
		}
		scope.Network = &ns
		return nil
	}
	return fmt.Errorf("unexpected YAML kind %v for network scope", node.Kind)
}

// parseRecall converts rawRecall to Recall, handling the polymorphic
// thwarted_stoop field.
func parseRecall(raw *rawRecall) (*Recall, error) {
	r := &Recall{
		SuccessCriteria: raw.SuccessCriteria,
		AbortOn: AbortOn{
			BudgetExhausted: raw.AbortOn.BudgetExhausted,
			Timeout:         raw.AbortOn.Timeout,
			Explicit:        raw.AbortOn.Explicit,
		},
	}

	// Parse ThwartedStoop: may be string "any"/"first" or list of rules
	ts := &raw.AbortOn.ThwartedStoop
	if ts.Kind == 0 {
		// absent
	} else if ts.Kind == yaml.ScalarNode {
		val := strings.TrimSpace(ts.Value)
		if val != "any" && val != "first" {
			return nil, fmt.Errorf("abort_on.thwarted_stoop: expected \"any\" or \"first\", got %q", val)
		}
		r.AbortOn.ThwartedStoop = ThwartedStoopSpec{Value: val}
	} else if ts.Kind == yaml.SequenceNode {
		if len(ts.Content) == 0 {
			return nil, fmt.Errorf("abort_on.thwarted_stoop: the rule list is empty")
		}
		var rules []ThwartRule
		for i, item := range ts.Content {
			if item.Kind != yaml.MappingNode {
				return nil, fmt.Errorf("abort_on.thwarted_stoop[%d]: a rule is a mapping with match and then", i)
			}
			for k := 0; k+1 < len(item.Content); k += 2 {
				if key := item.Content[k].Value; key != "match" && key != "then" {
					return nil, fmt.Errorf("abort_on.thwarted_stoop[%d]: unknown key %q (want match, then)", i, key)
				}
			}
			var rule ThwartRule
			if err := item.Decode(&rule); err != nil {
				return nil, fmt.Errorf("abort_on.thwarted_stoop[%d]: %v", i, err)
			}
			if err := rule.Validate(); err != nil {
				return nil, fmt.Errorf("abort_on.thwarted_stoop[%d]: %v", i, err)
			}
			rules = append(rules, rule)
		}
		r.AbortOn.ThwartedStoop = ThwartedStoopSpec{Rules: rules}
	} else {
		return nil, fmt.Errorf("abort_on.thwarted_stoop: unexpected YAML kind")
	}

	return r, nil
}

func contains(slice []string, s string) bool {
	for _, v := range slice {
		if v == s {
			return true
		}
	}
	return false
}

// attach SHA256 during parse — called in ParseBytes after building fp

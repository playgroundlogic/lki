package gauntlet

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"

	"github.com/playgroundlogic/lki/internal/flightplan"
)

// Plan is a compiled cast plan: the output of flightplan-compile. It is
// opaque; obtain one with LoadPlan or ParsePlan and pass it to
// StartSession.
type Plan struct {
	p *flightplan.CastPlan
}

// LoadPlan reads a compiled cast plan (YAML or JSON) from path.
func LoadPlan(path string) (*Plan, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("LoadPlan: %w", err)
	}
	p, err := ParsePlan(data)
	if err != nil {
		return nil, fmt.Errorf("LoadPlan %s: %w", path, err)
	}
	return p, nil
}

// ParsePlan parses a compiled cast plan (YAML or JSON).
func ParsePlan(data []byte) (*Plan, error) {
	var cp flightplan.CastPlan
	if err := yaml.Unmarshal(data, &cp); err != nil {
		return nil, fmt.Errorf("parse cast plan: %w", err)
	}
	if cp.CastPlanVersion == "" {
		return nil, fmt.Errorf("not a cast plan (missing cast_plan_version)")
	}
	return &Plan{p: &cp}, nil
}

// PlanFromCompiled wraps a plan compiled in-process. It is for callers
// inside this module, which can use the flight-plan compiler directly;
// other modules use LoadPlan or ParsePlan.
func PlanFromCompiled(cp *flightplan.CastPlan) *Plan {
	if cp == nil {
		return nil
	}
	return &Plan{p: cp}
}

// IsGuard reports whether this is a guard plan (flightplan-compile
// --guard): policy and audit with no quarry, limits or recall.
func (p *Plan) IsGuard() bool { return p.p.IsGuard() }

// Bird is the model the flight plan declares.
func (p *Plan) Bird() string { return p.p.Bird }

// Quarry is the cast's goal, as written in the flight plan.
func (p *Plan) Quarry() string { return p.p.Quarry }

// Falconer is the human operator accountable for the cast.
func (p *Plan) Falconer() string { return p.p.Falconer }

// Budget returns the cast's token budget: limit in units of resource,
// which is "tokens" or "cents" (a currency budget). A limit of 0 or less
// means unlimited.
func (p *Plan) Budget() (limit int64, resource string) {
	return p.p.Runtime.CostLimitUnits, p.p.Runtime.CostLimitResource
}

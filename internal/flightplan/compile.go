package flightplan

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/playgroundlogic/lki/internal/cedar"
	"github.com/playgroundlogic/lki/internal/projection"
	"github.com/playgroundlogic/lki/internal/spec"
)

// CompileConfig holds configuration for the compiler.
type CompileConfig struct {
	// SpecsDir is the path to the specs/cli/ directory.
	SpecsDir string
	// CompilerVersion is embedded in cast plan provenance.
	CompilerVersion string
	// Strict: if true, treat validation warnings as errors.
	Strict bool
	// Guard compiles a guard plan (ValidateGuard): the output has mode
	// "guard", no quarry, no runtime limits and no recall (#56).
	Guard bool
}

// Compile orchestrates the full compilation pipeline:
//  1. Load + validate the flight plan
//  2. Load all v0.2 specs from SpecsDir
//  3. Match specs against the flight plan scope
//  4. Project Cedar policies for included specs
//  5. Generate tenant template Cedar from flight plan constraints
//  6. Assemble and return the CastPlan
func Compile(fp *FlightPlan, cfg CompileConfig) (*CastPlan, error) {
	// Validate the flight plan first
	var warnings []ValidationIssue
	validateFn := Validate
	if cfg.Guard {
		validateFn = ValidateGuard
	}
	if err := validateFn(fp); err != nil {
		ve, ok := err.(*ValidationError)
		if !ok || ve.HasErrors() || cfg.Strict {
			return nil, fmt.Errorf("flight plan validation failed: %w", err)
		}
		warnings = ve.Issues
	}

	// Load specs: the latest intent versions at the plan's LKI format.
	catalog, err := spec.LoadCatalog(cfg.SpecsDir)
	if err != nil {
		return nil, fmt.Errorf("load specs from %s: %w", cfg.SpecsDir, err)
	}
	format := fp.RequiresLKIVersion
	if format == "" {
		format = DefaultLKIVersion
	}
	specs := catalog.LatestList(format)
	if len(specs) == 0 {
		return nil, fmt.Errorf("no specs at lki_version %s found in %s", format, cfg.SpecsDir)
	}

	// Match specs against scope
	var allowed, omitted []IntentRecord
	var includedSpecs []*spec.Spec

	// Sort specs by intent name for deterministic ordering
	sort.Slice(specs, func(i, j int) bool {
		return specs[i].Spec.Intent < specs[j].Spec.Intent
	})

	for _, s := range specs {
		result := MatchSpec(s, fp)
		if result.Included {
			allowed = append(allowed, IntentRecord{
				Intent:         s.Spec.Intent,
				IntentVersion:  s.Spec.IntentVersion,
				ReasonIncluded: result.Reason,
			})
			includedSpecs = append(includedSpecs, s)
		} else {
			omitted = append(omitted, IntentRecord{
				Intent:        s.Spec.Intent,
				IntentVersion: s.Spec.IntentVersion,
				ReasonOmitted: result.Reason,
			})
		}
	}

	// Project Cedar policies for included specs
	safetyFloorText, baselines, err := projectPolicies(includedSpecs)
	if err != nil {
		return nil, fmt.Errorf("policy projection: %w", err)
	}

	// Generate tenant template from flight plan scope
	tenantText := buildTenantTemplate(fp, includedSpecs)

	// Parse budget for runtime spec. A guard plan has no lifecycle: no
	// timeout, stoop limit, budget or recall.
	var runtime RuntimeSpec
	var recall CastRecall
	mode := ""
	if cfg.Guard {
		mode = PlanModeGuard
		recall.AbortOnThwartedStoop = false
	} else {
		runtime, err = buildRuntimeSpec(fp)
		if err != nil {
			return nil, fmt.Errorf("budget parsing: %w", err)
		}
		recall = buildCastRecall(fp)
	}

	plan := &CastPlan{
		CastPlanVersion: "0.1",
		Mode:            mode,
		Quarry:          fp.Quarry,
		Bird:            fp.Bird,
		Falconer:        fp.Falconer,
		CedarPolicies: CedarPolicies{
			SafetyFloor:    safetyFloorText,
			Baselines:      baselines,
			TenantTemplate: tenantText,
		},
		Runtime:         runtime,
		Recall:          recall,
		SuccessCriteria: fp.Recall.SuccessCriteria,
		Metadata:        fp.Metadata,
		CompiledFrom: CompiledFrom{
			FlightPlanVersion: flightPlanVersionOrDefault(fp.FlightPlanVersion),
			FlightPlanSHA256:  fp.SHA256(),
			CompilerVersion:   cfg.CompilerVersion,
			CompiledAt:        time.Now().UTC().Format(time.RFC3339),
			WorkspaceOverride: fp.WorkspaceOverride,
		},
		AllowedIntents: allowed,
		OmittedIntents: omitted,
		Warnings:       warnings,
	}

	return plan, nil
}

// projectPolicies runs cedar-from-lki's projection for each included spec and
// assembles the safety floor (merged, deduplicated) and per-spec baselines.
func projectPolicies(specs []*spec.Spec) (safetyFloor string, baselines map[string]string, err error) {
	baselines = make(map[string]string)

	// Collect safety floor policies from all specs, deduplicated by when-expression
	var floorPolicies []string
	seenFloor := map[string]bool{}

	for _, s := range specs {
		ps, err := projection.ProjectPolicies(s)
		if err != nil {
			return "", nil, fmt.Errorf("project %s: %w", s.Spec.Intent, err)
		}

		// Accumulate safety floor (deduplicate by when-expression)
		for _, p := range ps.Floor {
			if p.Kind == "note" {
				continue
			}
			key := p.Action + "|" + p.WhenExpr
			if !seenFloor[key] {
				seenFloor[key] = true
				floorPolicies = append(floorPolicies, cedar.EmitSinglePolicy(p))
			}
		}

		// Baseline: emit per-spec
		baseText := cedar.EmitBaseline(ps)
		if baseText != "" {
			baselines[s.Spec.Intent] = baseText
		}
	}

	safetyFloor = strings.Join(floorPolicies, "\n")
	return safetyFloor, baselines, nil
}

// GitInternalsPolicy protects repository metadata from user-facing mutations.
// Match every case variant for case-insensitive filesystems.
const GitInternalsPolicy = `forbid (
  principal,
  action in [Lki::Action::"Filesystem::Write", Lki::Action::"Filesystem::Delete"],
  resource
)
when {
  context.purpose == "user_facing" &&
  (resource.canonical like "*/.git" || resource.canonical like "*/.git/*" ||
   resource.canonical like "*/.giT" || resource.canonical like "*/.giT/*" ||
   resource.canonical like "*/.gIt" || resource.canonical like "*/.gIt/*" ||
   resource.canonical like "*/.gIT" || resource.canonical like "*/.gIT/*" ||
   resource.canonical like "*/.Git" || resource.canonical like "*/.Git/*" ||
   resource.canonical like "*/.GiT" || resource.canonical like "*/.GiT/*" ||
   resource.canonical like "*/.GIt" || resource.canonical like "*/.GIt/*" ||
   resource.canonical like "*/.GIT" || resource.canonical like "*/.GIT/*")
};
`

// buildTenantTemplate generates Cedar restrictions from the flight plan's scope.
// This is the flight-plan-specific TIER 3 content.
func buildTenantTemplate(fp *FlightPlan, included []*spec.Spec) string {
	var b strings.Builder

	b.WriteString("// Flight-plan-derived tenant restrictions\n")
	b.WriteString(fmt.Sprintf("// Compiled from: %s\n\n", fp.Path))

	// Workspace restriction: all filesystem actions must be within workspace
	if fp.Scope.Workspace != "" {
		b.WriteString("// Restrict all filesystem operations to the declared workspace\n")
		b.WriteString(fmt.Sprintf("// workspace: %s\n", fp.Scope.Workspace))
		b.WriteString(`forbid (
  principal,
  action in [Lki::Action::"Filesystem::Read", Lki::Action::"Filesystem::Write",
             Lki::Action::"Filesystem::Delete", Lki::Action::"Filesystem::Execute"],
  resource
)
when {
  !resource.is_within_working_dir
};
`)
		b.WriteString("\n")
		if fp.Scope.Mode == "read_only" {
			b.WriteString("// scope.mode read_only: no filesystem writes or deletes anywhere\n")
			b.WriteString(`forbid (
  principal,
  action in [Lki::Action::"Filesystem::Write", Lki::Action::"Filesystem::Delete",
             Lki::Action::"Filesystem::Execute"],
  resource
);
`)
			b.WriteString("\n")
		}
	}

	b.WriteString(GitInternalsPolicy)
	b.WriteString("\n")

	// Token budget bound (if set)
	pb := fp.Budget
	if pb.Tokens != "" {
		tokenCount, centCount, err := ParseTokenBudget(pb.Tokens)
		if err == nil && (tokenCount > 0 || centCount > 0) {
			b.WriteString("// Token budget bound (runtime enforces; Cedar records the limit)\n")
			if tokenCount > 0 {
				b.WriteString(fmt.Sprintf("// token_budget: %d tokens\n\n", tokenCount))
			} else {
				b.WriteString(fmt.Sprintf("// token_budget: %d cents\n\n", centCount))
			}
		}
	}

	// Network restrictions: if network is permitted, add host allowlist comment
	if fp.Scope.Network != nil && fp.Scope.Network.Outbound != nil {
		ob := fp.Scope.Network.Outbound
		if len(ob.Permit) > 0 && ob.Default != "permit_all" {
			b.WriteString("// Network outbound restricted to permitted hosts\n")
			b.WriteString("forbid (\n")
			b.WriteString("  principal,\n")
			b.WriteString(`  action == Lki::Action::"Network::Outbound",`)
			b.WriteString("\n  resource\n)\n")
			b.WriteString("unless {\n")
			for i, p := range ob.Permit {
				if i > 0 {
					b.WriteString("  ||\n")
				}
				if strings.HasPrefix(p.Host, "*.") {
					suffix := p.Host[1:] // ".example.com"
					b.WriteString(fmt.Sprintf("  resource.fqdn like %q\n", "*"+suffix))
				} else {
					b.WriteString(fmt.Sprintf("  resource.fqdn == %q\n", p.Host))
				}
			}
			b.WriteString("};\n\n")
		}
	}

	// Git restrictions: branch restriction if declared
	if fp.Scope.Git != nil && fp.Scope.Git.Branch != "" {
		b.WriteString("// Git branch restriction\n")
		b.WriteString("forbid (\n")
		b.WriteString("  principal,\n")
		b.WriteString(`  action == Lki::Action::"StateMutation::Write::Git",`)
		b.WriteString("\n  resource\n)\n")
		b.WriteString("when {\n")
		b.WriteString(fmt.Sprintf("  resource.current_branch != %q\n", fp.Scope.Git.Branch))
		b.WriteString("};\n")
	}

	return b.String()
}

// buildRuntimeSpec derives the RuntimeSpec from the flight plan's budget.
func buildRuntimeSpec(fp *FlightPlan) (RuntimeSpec, error) {
	var rt RuntimeSpec

	// Duration → timeout_ms
	durationStr := fp.Budget.Duration
	if durationStr == "" {
		durationStr = "30m" // default
	}
	d, err := ParseDuration(durationStr)
	if err != nil {
		return rt, fmt.Errorf("budget.duration: %w", err)
	}
	rt.TimeoutMS = DurationToMS(d)

	// Stoops
	rt.StoopLimit = fp.Budget.Stoops
	if rt.StoopLimit == 0 {
		rt.StoopLimit = 100 // default
	}

	// Tokens → cost_limit
	tokStr := fp.Budget.Tokens
	if tokStr == "" {
		tokStr = "1.00" // default $1.00
	}
	tokenCount, centCount, err := ParseTokenBudget(tokStr)
	if err != nil {
		return rt, fmt.Errorf("budget.tokens: %w", err)
	}
	if tokenCount > 0 {
		rt.CostLimitUnits = tokenCount
		rt.CostLimitResource = "tokens"
	} else if tokenCount == -1 {
		rt.CostLimitUnits = -1 // unlimited
		rt.CostLimitResource = "tokens"
	} else {
		rt.CostLimitUnits = centCount
		rt.CostLimitResource = "cents"
	}

	return rt, nil
}

// buildCastRecall translates flight plan recall into the cast plan's CastRecall.
func buildCastRecall(fp *FlightPlan) CastRecall {
	r := CastRecall{
		AbortOnBudgetExhausted: true, // default
		AbortOnTimeout:         true, // default
		AbortOnExplicitRecall:  true, // default
	}

	if fp.Recall.AbortOn.BudgetExhausted != nil {
		r.AbortOnBudgetExhausted = *fp.Recall.AbortOn.BudgetExhausted
	}
	if fp.Recall.AbortOn.Timeout != nil {
		r.AbortOnTimeout = *fp.Recall.AbortOn.Timeout
	}
	if fp.Recall.AbortOn.Explicit != nil {
		r.AbortOnExplicitRecall = *fp.Recall.AbortOn.Explicit
	}

	ts := fp.Recall.AbortOn.ThwartedStoop
	if ts.Value != "" {
		r.AbortOnThwartedStoop = ts.Value
	} else if len(ts.Rules) > 0 {
		r.AbortOnThwartedStoop = ts.Rules
	} else {
		r.AbortOnThwartedStoop = false
	}

	return r
}

// flightPlanVersionOrDefault is the declared flight plan format version,
// or "0.1" (the default Validate warns about) when none is declared.
func flightPlanVersionOrDefault(v string) string {
	if v == "" {
		return "0.1"
	}
	return v
}

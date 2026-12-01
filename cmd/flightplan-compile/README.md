# flightplan-compile

Compile an LKI flight plan to a cast plan.

## What this tool does

Given a flight plan YAML file (conforming to the v0.1 flight plan format
in [format/flight-plan/v0.1/FLIGHT_PLAN_FORMAT.md](../../format/flight-plan/v0.1/FLIGHT_PLAN_FORMAT.md)) and a directory of LKI v0.2 specs,
produce a **cast plan**, the document the gauntlet runtime executes.

The compiler:
1. Parses and validates the flight plan
2. Loads all v0.2 specs from the specs directory
3. Matches each spec's capability requirements against the flight plan's scope
4. Projects Cedar policies for included specs (reusing `cedar-from-lki` logic)
5. Builds a flight-plan-derived tenant template (workspace bounds, network
   allowlists, git branch restriction)
6. Assembles and emits the cast plan

The output is deterministic: same flight plan + same specs + same compiler
version produces byte-identical cast plans (modulo `compiled_at` timestamp).

## Usage

```
flightplan-compile [flags] <flight-plan.yaml>

Flags:
  --specs-dir=<path>   LKI specs directory (default: ./specs/cli)
  --output=<path>      File to write the compiled cast plan to (default: stdout)
  --format=yaml|json   Output format (default: yaml)
  --strict             Treat warnings as errors
  --guard              Compile a guard plan (scope and falconer only) for a
                       guard-mode session: no quarry, budget or recall
  --workspace=<dir>    Override scope.workspace (scope.git.repo moves with it
                       when it named the same directory)
  --version            Print compiler version and exit
```

`--output` and the workspace are different things. `--output` only chooses
where the compiled cast plan file is written. The directory the agent works
in is `scope.workspace` in the flight plan, which the compiler bakes into the
cast plan's Cedar policies. Writing `--output /tmp/workspace` doesn't make
`/tmp/workspace` the agent's workspace; `--workspace /tmp/workspace` does.

A relative `scope.workspace` or `scope.git.repo` resolves against the flight
plan file's directory, so a plan kept next to its project can say
`workspace: .`. When `--workspace` replaces the declared path, the cast plan
records the replacement as `compiled_from.workspace_override`, because
`flight_plan_sha256` covers the file as written.

## Validation

The compiler runs the draft's validation rules before it writes anything.
Errors stop the compile; warnings are printed to stderr and the compile
proceeds, unless `--strict` is set. Some warnings fire on every plan today:
there is no mews or eyrie registry to check `bird` and `falconer` against,
so `--strict` refuses every plan until those registries exist. The checks
that read the disk (the workspace exists, `git.repo` is a repository, the
git remote a pushing cast needs) run against the machine the compiler runs
on.

## Output: cast plan

The cast plan YAML has these top-level sections:

```yaml
cast_plan_version: "0.1"
quarry: ...         # preserved from flight plan
bird: ...
falconer: ...

cedar_policies:
  safety_floor: ...         # always emitted
  baselines:                # per included intent
    read_file: ...
    write_file: ...
  tenant_template: ...      # flight-plan-derived restrictions

runtime:
  timeout_ms: 600000
  stoop_limit: 50
  cost_limit_units: 50
  cost_limit_resource: cents

recall:
  abort_on_thwarted_stoop: any
  abort_on_budget_exhausted: true
  abort_on_timeout: true
  abort_on_explicit_recall: true

allowed_intents:
  - intent: commit_changes
    intent_version: "2.0.0"
    reason_included: capability_satisfied_by_scope

omitted_intents:
  - intent: fetch_url
    intent_version: "2.0.0"
    reason_omitted: "network outbound not permitted ..."

compiled_from:
  flight_plan_sha256: ...
  compiler_version: ...
  compiled_at: ...
```

## Exit codes

| Code | Meaning |
|------|---------|
| 0    | Success |
| 1    | Validation errors or parse failure |
| 2    | Usage error (bad flags) |

Core logic lives in `internal/flightplan/`.

# Flight Plan Format — v0.1

**Format version:** `0.1`
**Compatible with:** LKI format v0.2
**Status:** Shipped with lki 0.2.0. Immutable: corrections go in a new version.
**Implemented by:** `cmd/flightplan-compile` (compiler) and the gauntlet runtime (`gauntlet` package, `gauntlet cast`, `gauntlet mcp`, `lki-agent`)

## Why flight plans

The LKI/Cedar substrate (format spec, intent specs, Cedar projections,
audit log structure, resolver pipeline) is the *enforcement substrate*.
It's dense by necessity — Cedar policy authoring, type catalogs,
projection rules, three-axis state mutation semantics. That density is
appropriate for substrate and inappropriate for the surface a human
operator sees.

Working backwards from "how does a human declare what an agent is
allowed to do" reveals the missing layer: the flight plan, the
operator's contract with a cast. A flight plan is to the LKI substrate
what a Terraform configuration is to provider Go code, or a Kubernetes
manifest to controller logic. Users write flight plans; the substrate
enforces them; the compiler between is small but architecturally
significant.

Three layers, three audiences:

| Layer | Artifact | Audience |
|---|---|---|
| User-facing | Flight plans | Falconers (operators casting agents) |
| Policy-authoring | Cedar tenant templates | Privileged operators / platform admins |
| Substrate | LKI specs, type catalog, tool registry, projection rules | Maintainers |

Most operators only see the flight plan. They never write Cedar or LKI
specs.

## Live quill emission

During a cast, the gauntlet prints one line per stoop and one per
recall:

```
cast/8f2a3b4c stoop/03 Filesystem::Write /path/to/configs/db.yaml   ALLOW   4ms
cast/8f2a3b4c stoop/08 Network::Outbound api.example.com:443/https   THWART   policy: no-network-permitted
cast/8f2a3b4c recall  thwarted_stoop
```

Fields: cast ID, stoop number, Cedar action, primary resource, decision
(`ALLOW` or `THWART`), then duration for allowed stoops or the
determining policy for thwarted ones. A guard session (see "Guard
plans") prefixes its lines `guard/<session-id>` instead of
`cast/<id>`. `gauntlet quills --cast <id>` shows the full Chapter 10
entries.

## Purpose

A flight plan is the operator's structured contract with a cast. It
declares:

- What the agent should do (`quarry`)
- Which bird flies the cast (`bird`)
- Who authorizes the flight (`falconer`)
- Where the agent may operate (`scope`)
- What it costs (`budget`)
- When to recall it (`recall`)

The flight plan compiler translates this into the LKI/Cedar substrate
the gauntlet runtime enforces. The flight plan is what humans write;
the substrate is what the runtime consumes; the compiler is the
bridge.

## Document structure

A flight plan is a single YAML document with the top-level fields
described in this section. All top-level fields except `quarry`,
`bird`, `falconer`, `scope`, and `recall` are optional with defaults.

```yaml
flight_plan_version: "0.1"
requires_lki_version: "0.2"

quarry: <string, required>
bird: <reference, required>
falconer: <reference, required>

scope: <Scope, required>
budget: <Budget, optional, defaults below>
recall: <Recall, required>

metadata: <Metadata, optional>
```

### Versioning fields

**`flight_plan_version`** — the version of THIS format. Required.
Currently only `"0.1"` is defined. The compiler refuses to consume
flight plans declaring an unsupported version.

**`requires_lki_version`** — the LKI format version this flight plan
is compatible with. Required. The compiler refuses to consume flight
plans declaring an LKI version it can't project against.

If omitted, each defaults (to `"0.1"` and `"0.2"`) with a validation
warning, so `--strict` refuses a plan that omits them. Explicit
declaration is recommended.

### `quarry` (string, required)

The structured statement of what the agent should accomplish. Treated
as a multi-line string. The LLM consumes this as its briefing.

The quarry is **prose**, not structured. Decomposition into structured
sub-goals is deferred to a later version of this format. In v0.1,
clarity of the prose is the operator's responsibility.

Convention: write the quarry as a sequence of imperative statements,
each on its own line. Bullets and numbered lists are permitted but
not required.

```yaml
quarry: |
  Migrate JSON config files in ./configs/ to YAML.
  Create one .yaml per .json with identical structure.
  Delete the .json files after successful migration.
  Commit the result with message "Migrate configs to YAML".
```

### `bird` (string, required)

Reference to the LLM that flies the cast. Currently a free-form
string identifier; future versions resolve this against the mews
registry which records bird identity, capability attestations
(bewits), and pricing characteristics.

In v0.1 the value is a model identifier such as `claude-sonnet-5-5`.
The compiler does not check that the bird is callable. It emits the
reference into the cast plan and warns that no mews registry could
verify it. The runtime records it in every quill entry as the
principal label `bird:<id>`.

```yaml
bird: claude-sonnet-5-5
```

### `falconer` (string, required)

The principal authorizing the flight. Currently an email address;
future versions resolve this against the eyrie principal registry
which provides authentication and signing keys. The compiler warns
that no registry could verify it.

```yaml
falconer: scott@playgroundlogic.co
```

### `scope` (Scope, required)

The load-bearing section. Declares which resources the agent may
touch and which operations it may perform on each. Compiles to the
authorization layer of the cast — Cedar permits matching the
declared scope; default-deny for everything else.

```yaml
scope:
  workspace: <FilePath, optional>
  mode: <read_write | read_only, optional, default: read_write>
  git: <GitScope, optional>
  network: <NetworkScope, optional, default: deny>
  process: <ProcessScope, optional, default: deny>
  state_mutations: <list<StateMutationScope>, optional>
```

**`workspace`** — a single filesystem path. The agent may read, write,
delete, and execute files within this path and its descendants.
Equivalent to a Cedar permit on `Filesystem::*` actions where
`resource.path` satisfies `is_within_working_dir == true` with
`working_dir == workspace`. A relative path resolves against the
directory holding the flight plan file, so a plan kept beside its
project can say `workspace: .`. The compiler's `--workspace` flag
replaces the declared path at compile time; the cast plan records the
replacement in `compiled_from.workspace_override`.

**`mode`** — what the workspace grant covers. `read_write`, the
default, grants every filesystem operation. `read_only` grants reads
only: the compiler omits every intent that declares a filesystem
write, delete or execute capability or a state mutation, and the
tenant template adds a `forbid` on `Filesystem::Write`,
`Filesystem::Delete` and `Filesystem::Execute` so the restriction
holds even against a hand-edited intent list. A `read_only` plan
can't declare `git`, since a commit writes the repository.

**`git`** — git-specific scope. It admits intents that mutate a git
repository (in LKI v0.2, `commit_changes`). When `branch` is set, the
tenant template forbids commits to any other branch.

```yaml
git:
  repo: <FilePath, defaults to workspace>
  branch: <string, defaults to current branch>
  push: <bool, default: false>      # if true, allows Network::Outbound to git remote
  commit_only: <bool, default: false>  # if true, no branch creation, merging, etc.
```

LKI v0.2 ships no intent that pushes, creates branches or merges, so
`push` and `commit_only` constrain nothing yet beyond validation:
`push: true` requires an outbound permit for the remote (see
"Validation rules").

**`network`** — network access scope. Default `deny`.

```yaml
network:
  outbound: <NetworkOutbound, optional>
  inbound: <NetworkInbound, optional, default: deny>
```

`inbound` is reserved; v0.1 compilers permit no inbound access.
Where `NetworkOutbound` is:

```yaml
outbound:
  permit:
    - host: <string, wildcard supported>
      port: <int | string, "*" allowed>
      protocol: <string, "https" | "http" | "tcp" | "udp">
  default: <"deny", default> | <"permit_all">  # avoid permit_all in production
```

The default `deny` for both `network` (the whole section) and
`outbound.default` is intentional: explicit-permit is the safer
posture for production casts.

**`process`** — process spawn scope. Default `deny`. An intent whose
implementation spawns a tool is admitted when that tool is permitted
here; spawns an intent marks `implementation_detail` (its own tool
running inside the workspace) are covered by `workspace`, and a `git`
spawn by `git`. When permitted:

```yaml
process:
  permit:
    - tool: <string, references Tool registry entry>
```

**`state_mutations`** — list of permitted state mutations beyond
filesystem and git. Each entry names an LKI state_mutation
capability's resource_type.

```yaml
state_mutations:
  - resource_type: <string, e.g. "DatabaseRow@1.x">
    resource_identifier: <string, scope expression>
    operation: <string, e.g. "update">
```

This is the extension point for casts that need higher-level state
mutations (database writes, API calls with side effects, etc.). Git
mutations are covered by `git`, and `FilePath` durability mutations
(atomic rename, fsync) by `workspace`; other types match on
`resource_type`, ignoring its version suffix.

### `budget` (Budget, optional, defaults declared)

Resource budgets for the cast. v0.1 budgets are hard bounds; soft
bounds with breach handling depend on LKI v0.3 (F-034).

```yaml
budget:
  duration: <Duration, default: 30m>
  tokens: <int | currency_amount, default: 1.00>  # $1.00 worth of tokens at bird's pricing
  stoops: <int, default: 100>
  cost: <currency_amount, optional>  # reserved; see below
```

**Unit parsing rules:**
- `Duration`: `5m`, `10m`, `1h`, `30s`, `1h30m`. ISO 8601 also accepted (`PT5M`).
- Currency: `50¢`, `1.00`, `$1.00`, `1USD`, `0.50EUR`. Defaults to USD.
- `tokens` accepts either an integer token count or a currency amount.
  The runtime sees stoops, not model calls, so it enforces either form
  against the usage the agent reports after each model turn (Surface A
  `ReportUsage`): a count against reported tokens, a currency amount
  against reported cost, which the agent prices at the bird's rates.
- `stoops`: integer count of LKI intent invocations.
- `cost` is reserved. v0.1 compilers validate its syntax and do not
  enforce it; express a spending cap as `tokens: <currency_amount>`.

If a budget field is omitted, the cast inherits the default. An
operator wanting an unlimited token budget declares it explicitly
(`tokens: unlimited`); the compiler warns, and once tenant policy
exists it may refuse such plans.

### `recall` (Recall, required)

Conditions for terminating the cast. At least one abort condition
must be declared.

```yaml
recall:
  success_criteria: <list<string>, optional>
  abort_on:
    thwarted_stoop: <"any" | "first" | list<rule>>
    budget_exhausted: <bool, default: true>
    timeout: <bool, default: true>
    explicit: <bool, default: true>  # falconer can recall explicitly via CLI
```

**`success_criteria`** — declarative statements about the desired
final state. Nothing verifies them in v0.1; they are recorded in the
cast plan for post-flight review.

**`abort_on.thwarted_stoop`** — what to do when Cedar denies an
agent action. `any` (terminate on any thwart) or `first` (terminate
on the first thwart, regardless of category) are equivalent today.
A list of rules gives finer control, for example "abort on network
thwarts but continue on filesystem thwarts":

```yaml
abort_on:
  thwarted_stoop:
    - match: "Network::*"
      then: abort
    - match: "Filesystem::*"
      then: continue
```

- `match` names the Cedar action of a denied request. It is an exact
  action (`Filesystem::Write`), a category prefix (`Network::*`), or
  `*` for any action. A trailing `::*` is the only wildcard.
- `then` is `abort` (recall the cast with `thwarted_stoop`) or
  `continue` (record the thwart and let the agent carry on).
- Rules are checked in order. The first rule that matches any of the
  stoop's denied actions decides.
- A thwart that no rule matches aborts. A refusal nobody anticipated
  therefore still stops the cast, and so does one refused before
  policy evaluation (for example, an unknown intent).
- Malformed rules fail compilation: a missing or unknown key, `then`
  other than `abort`/`continue`, a `match` that isn't an action name,
  or an empty list.
- A list whose rules can never abort (only `continue`, or a `*`
  catch-all `continue` ahead of every `abort`) doesn't count toward
  the "at least one abort condition" check.

**`abort_on.budget_exhausted`** — abort when any budget axis is
exhausted. Default true.

**`abort_on.timeout`** — abort when `budget.duration` elapses.
Default true.

**`abort_on.explicit`** — allow falconer to recall explicitly via
CLI. Default true. The falconer recalls by interrupting the process
running the cast, or from another terminal with `gauntlet recall
--cast <id>`, which the runtime honors before the next stoop; either
way the summary records `explicit`. With `false`, `gauntlet recall`
is ignored. An interrupt still ends the cast, since the process is
stopping, and the summary records `interrupted` instead.

### `metadata` (Metadata, optional)

Operator-supplied tags for organizational tracking. Not consumed by
the compiler; recorded in the audit log for filtering and review.

```yaml
metadata:
  ticket: <string, optional>
  description: <string, optional>
  tags: <list<string>, optional>
```

### Guard plans

A guard plan configures guard mode (see the
[integration contract](../../../contract/v0.1/INTEGRATION_CONTRACT.md)): an
always-on session in which every tool call is
policy-checked and quilled, with no bounded cast. It is a flight plan
with only the versioning fields, `falconer`, an optional `bird` and
`scope`; `quarry`, `budget` and `recall` are errors. Compile it with
`flightplan-compile --guard`. The output is a cast plan with
`mode: guard`, no quarry, zero runtime limits and no recall; its Cedar
policies come from the scope exactly as a cast's do. A guard session
checks and quills every stoop and is never recalled; its quill
entries carry no `cast_id` and are identified by
`principal.session_id` and the label `mode:guard`.

```yaml
flight_plan_version: "0.1"
requires_lki_version: "0.2"
falconer: scott@playgroundlogic.co
scope:
  workspace: /home/scott/src/configs-demo
  mode: read_only
  network: deny
```

## Defaults

When a flight plan omits an optional field, the compiler applies
these defaults:

| Field | Default | Rationale |
|---|---|---|
| `network` | `deny` | Safer-by-default; explicit permit required |
| `process` | `deny` | Safer-by-default; explicit permit required |
| `git.push` | `false` | Local commits only unless explicitly permitted |
| `budget.duration` | `30m` | Generous but bounded |
| `budget.tokens` | `1.00` | $1.00 worth at bird's pricing; ~modest |
| `budget.stoops` | `100` | Generous; most casts use far fewer |
| `recall.abort_on.budget_exhausted` | `true` | Aborting on exhaustion is the safe default |
| `recall.abort_on.timeout` | `true` | Aborting on timeout is the safe default |
| `recall.abort_on.explicit` | `true` | Falconer recall always permitted |

## Compilation contract

The compiler consumes a flight plan and produces a **cast plan**, the
document the gauntlet runtime executes. The cast plan has the
following shape:

```yaml
cast_plan_version: "0.1"
mode: guard          # present only for a guard plan

# Identifying fields preserved from the flight plan
quarry: <string>     # empty for a guard plan
bird: <string>
falconer: <string>

# Compiled authorization layer (Cedar)
cedar_policies:
  safety_floor: <cedar policy text>       # merged across included intents
  baselines:                              # per included intent
    <intent>: <cedar policy text>
  tenant_template: <cedar policy text>    # this plan's scope restrictions

# Runtime enforcement specifications
runtime:
  timeout_ms: <int>
  stoop_limit: <int>
  cost_limit_units: <int>
  cost_limit_resource: <string, "tokens" | "cents" | etc.>

# Recall triggers
recall:
  abort_on_thwarted_stoop: <bool | rule_list>
  abort_on_budget_exhausted: <bool>
  abort_on_timeout: <bool>
  abort_on_explicit_recall: <bool>

# Success criteria (passthrough; runtime doesn't verify in v0.1)
success_criteria: <list<string>>

# Metadata passthrough
metadata: <Metadata>

# Provenance
compiled_from:
  flight_plan_version: "0.1"     # the format the source was compiled as
  flight_plan_sha256: <string>   # of the flight plan file as written
  compiler_version: <string>
  compiled_at: <timestamp>
  workspace_override: <FilePath, present only when --workspace was used>

# Intent inclusion audit
allowed_intents:
  - {intent: <name>, intent_version: <semver>, reason_included: <string>}
omitted_intents:
  - {intent: <name>, intent_version: <semver>, reason_omitted: <string>}
```

An intent is included when every capability it declares is covered by
the scope; `omitted_intents` records why each other intent was left
out. A guard plan's `runtime` fields are zero and its `recall` fields
are false.

The compiler is deterministic: the same flight plan, compiler version
and specs produce byte-identical cast plans apart from `compiled_at`.

## Validation rules

The compiler runs these checks before producing a cast plan. Each
check has a category for fixture-based testing.

**Schema validation:**
- All required top-level fields present
- Field types match declared types
- Enum-typed fields contain valid values
- `flight_plan_version` and `requires_lki_version` declare supported versions
- `scope.mode` is `read_write` or `read_only`
- `scope.workspace` and `scope.git.repo` are absolute once relative paths are resolved against the plan file's directory

**Reference validation:**
- `bird` references a known bird (when mews registry exists; warning otherwise)
- `falconer` references a known principal (when eyrie registry exists; warning otherwise)
- `scope.workspace` path exists on disk (warning if missing; error if it isn't a directory)
- `scope.git.repo` (default: the workspace) is inside a git repository (warning if the path is missing, so a plan can be compiled before its workspace is created; error otherwise)
- Tools referenced in `scope.process.permit` exist in tool registry (warning while the registry has no entries)

**Coherence validation:**
- `recall.abort_on` has at least one true condition
- `scope.mode: read_only` doesn't appear together with `scope.git`
- `budget` fields parse correctly (units, types)
- `scope.network.outbound.permit` doesn't include the loopback or link-local addresses (unless explicitly opted in)
- `git.push: true` requires corresponding `network.outbound.permit` for the git remote. The compiler reads the remote (`origin`, or the only remote) from the repository's config and requires a permit whose host covers it; a remote on the local filesystem needs none. When the remote can't be read, a declared permit list passes with a warning and an empty one is an error
- `budget.tokens: unlimited` warns while no tenant policy is available to accept or refuse it

**Capability scope validation:**
- The declared scope is sufficient for the bird's permitted LKI intents (warning if the bird could need capabilities not declared). This needs the mews registry to say which intents a bird is permitted; until it exists, the `bird` warning above stands in for it
- The declared scope doesn't exceed tenant policy limits (when tenant policy is available)

Errors fail compilation. Warnings produce diagnostic output but
allow compilation to proceed; a `--strict` flag treats warnings as
errors. Until the mews and eyrie registries exist, every plan carries
the `bird` and `falconer` warnings, so `--strict` refuses every plan;
that is deliberate, since a strict compile promises every reference
was checked.

## Examples

### Example 1: The JSON-to-YAML demo

The canonical demo flight plan:

```yaml
flight_plan_version: "0.1"
requires_lki_version: "0.2"

quarry: |
  Migrate JSON config files in ./configs/ to YAML.
  Create one .yaml per .json with identical structure.
  Delete the .json files after successful migration.
  Commit the result with message "Migrate configs to YAML".

bird: claude-sonnet-5-5
falconer: scott@playgroundlogic.co

scope:
  workspace: /home/scott/src/configs-demo
  git:
    repo: /home/scott/src/configs-demo
    branch: main
    push: false
  network: deny

budget:
  duration: 10m
  tokens: 50¢
  stoops: 50

recall:
  success_criteria:
    - "All .json files in ./configs/ have corresponding .yaml versions"
    - "Original .json files are removed"
    - "Exactly one git commit was made"
  abort_on:
    thwarted_stoop: any
    budget_exhausted: true
    timeout: true
```

### Example 2: A read-only investigation cast

For an agent that explores a codebase without modifying anything:

```yaml
flight_plan_version: "0.1"
requires_lki_version: "0.2"

quarry: |
  Investigate the data flow from POST /api/orders through to the database.
  Identify which functions handle the request and document the call chain.
  Note any error-handling gaps.

bird: claude-sonnet-5-5
falconer: alice@example.com

scope:
  workspace: /home/alice/src/backend
  mode: read_only    # reads only; write_file and remove_files are omitted
  network: deny
  # No git scope = no commits permitted
  # No process scope = no shell commands

budget:
  duration: 20m
  tokens: 2.00
  stoops: 200

recall:
  abort_on:
    thwarted_stoop: any
    budget_exhausted: true
    timeout: true

metadata:
  ticket: BACK-1842
  description: "Audit data flow for security review"
```

### Example 3: A cast with permitted outbound network

For an agent fetching documentation from a specific source:

```yaml
flight_plan_version: "0.1"
requires_lki_version: "0.2"

quarry: |
  Fetch the latest OpenAPI spec from https://api.example.com/openapi.json
  Generate Go client stubs in ./internal/client/

bird: claude-sonnet-5-5
falconer: bob@example.com

scope:
  workspace: /home/bob/src/api-client
  network:
    outbound:
      permit:
        - host: api.example.com
          port: 443
          protocol: https
      default: deny

budget:
  duration: 15m
  tokens: 1.50

recall:
  abort_on:
    thwarted_stoop: any
    budget_exhausted: true
    timeout: true
```

## Deferred to later versions

The following are explicitly out of scope for v0.1:

1. **Multi-bird casts.** One flight plan, multiple agents
   collaborating with role separation (one writes, one reviews).
   v0.1 is single-bird only.

2. **Conditional scopes.** "Permit network access only if the bird
   has already produced a draft." This requires dynamic scope
   adjustment during the cast — runtime feature beyond v0.1.

3. **Sub-cast spawning.** A flight plan that delegates work to
   sub-flight-plans (one cast spawns another). v0.1 is flat.

4. **Approval workflow integration.** When LKI v0.3 ships F-034
   (breach handling with `request_approval` mode), flight plans need
   syntax for declaring approver principals and timeouts.

5. **Natural-language quarry compilation.** Translation of free-form
   English to a draft flight plan, LLM-mediated, with the resulting
   plan reviewed before substrate enforcement. Architecturally
   accommodated by the v0.1 design; UX is v0.2+ territory.

6. **Cast-time scope amendments.** Allowing the falconer to extend
   the budget or add a network permit mid-cast. v0.1 plans are
   immutable once submitted.

7. **Cost reconciliation.** v0.1 enforces hard bounds; soft bounds
   with various responses (warn, request approval, deduct from pool,
   throttle) depend on LKI v0.3's breach handling.

## Companion documents

- [../../v0.2/LKI_FORMAT.md](../../v0.2/LKI_FORMAT.md) — the LKI substrate
  this flight plan compiles into
- [F-034 (#21)](https://github.com/playgroundlogic/lki/issues/21) — breach
  handling, which affects a later version's budget semantics
- [F-039 (#26)](https://github.com/playgroundlogic/lki/issues/26) — engine-agnostic
  framing affects whether flight plans must produce Cedar or could target
  other enforcement engines

## Versioning

This document is immutable. A correction or extension ships as a new
flight plan format version, `format/flight-plan/v0.2/`, and compilers
refuse a `flight_plan_version` they don't support. Candidate changes
are tracked as GitHub issues.

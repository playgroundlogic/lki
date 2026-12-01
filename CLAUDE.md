# CLAUDE.md — Working in this repo

This document orients Claude (Code or otherwise) when working on the LKI
project. Read it first; it tells you what to read next.

## Quick start

**The first time you touch this repo:**
1. Read this file (you are here)
2. Read [README.md](README.md) for the project elevator pitch
3. Skim the chapter list in [format/v0.2/LKI_FORMAT.md](format/v0.2/LKI_FORMAT.md) — don't read 3476 lines; just scan section headings until you know what's where
4. Look at one spec end-to-end (suggest [specs/cli/fetch_url/v2.0.0.yaml](specs/cli/fetch_url/v2.0.0.yaml) — it's the lightest) and its projection
5. Skim the [project board](https://github.com/orgs/playgroundlogic/projects/4) and the open [findings](https://github.com/playgroundlogic/lki/issues?q=is%3Aopen+label%3Atype%3Afinding) for active work and design questions

**For specific tasks, after the above:**

| Task | Read |
|---|---|
| Edit or migrate a spec | [migrations/v0.1-to-v0.2.md](migrations/v0.1-to-v0.2.md) plus the spec in question |
| Add a new finding | Open an issue with the **Finding** template; see "Project tracking" below |
| Add a design doc, or unsure where a new doc goes | [DOC_ORGANIZATION.md](DOC_ORGANIZATION.md) |
| Implement any tool | [TOOLING.md](TOOLING.md) for layout, conventions, and dependencies |
| Work on `cedar-from-lki` | [cmd/cedar-from-lki/README.md](cmd/cedar-from-lki/README.md), Chapter 9 of format spec, v2.0.0 projections under [projections/](projections/) |
| Work on `lki-validate` | [cmd/lki-validate/README.md](cmd/lki-validate/README.md) and the full format spec |
| Implement `lki-migrate` | [cmd/lki-migrate/README.md](cmd/lki-migrate/README.md) and [migrations/v0.1-to-v0.2.md](migrations/v0.1-to-v0.2.md) |
| Work on flight plan compiler | [format/flight-plan/v0.1/FLIGHT_PLAN_FORMAT.md](format/flight-plan/v0.1/FLIGHT_PLAN_FORMAT.md) and [cmd/flightplan-compile/README.md](cmd/flightplan-compile/README.md) |
| Work on the gauntlet / Surface A | [contract/v0.1/INTEGRATION_CONTRACT.md](contract/v0.1/INTEGRATION_CONTRACT.md) and [gauntlet/gauntlet.go](gauntlet/gauntlet.go) |
| Work on the reference agent | [cmd/lki-agent/README.md](cmd/lki-agent/README.md); see the LLM seam (llm.go) and RunCast (main.go) |
| Run the demo end-to-end | [demo/README.md](demo/README.md) — start here for the full walkthrough |
| Inspect a quill log | `gauntlet quills --cast <id>` or `--verbose` for full Chapter 10 fields |
| Understand falconry vocabulary | See "Vocabulary" section below |

## Project identity

LKI (LLM Knowledge Intent) is a format for declaring agent-invokable
operations under Cedar policy enforcement, plus an audit log substrate
for verifying what happened.

LKI is **the substrate** under any agent runtime that needs:
- Verifiable capability constraints (Cedar PDP-enforced)
- Reproducible audit trails (content-addressed entries)
- Multi-tool implementation routing (specs → resolved invocations)
- Optional specialized model training (Tool-SI, deferred until justified)

LKI is **not**:
- An agent framework. (Agenkit is the framework that will consume LKI.)
- A tool registry per se. (Tool entities live within LKI but aren't its purpose.)
- A natural language interface. (Flight plans are the user surface above LKI; LKI itself is structured.)
- An LLM provider. (LLMs consume LKI specs as tool definitions.)

The closest analogues in adjacent domains: protobuf for RPC (LKI for
agent operations), Cedar policy for IAM (LKI is the layer above Cedar
that produces the policies), OCI image manifests for containers (LKI is
the spec format for invocations the way OCI is the format for images).

## Discipline rules

These are non-negotiable conventions. Violating them creates work
later; following them lets the project compound.

### Version immutability

**Once shipped, a format version is immutable.** This applies to:
- Format specs (`format/v0.x/LKI_FORMAT.md`)
- Intent specs (`specs/cli/<intent>/v<N>.x.y.yaml`)
- Type and entity registry versions
- Cedar projection artifacts (when keyed to a spec version)

Corrections go in a new version, not by editing the shipped one.

**Edge case — infrastructure metadata:** Link target cleanup (fixing
broken markdown links that point to moved files) is allowed without a
version bump. This was decided pragmatically during the v0.2 ship; the
principle is that semantic content is immutable but path metadata can
be corrected. Any change to actual format chapter content or spec
behavior requires a version bump.

If unsure, default to "create a new version" — the cost of a version
bump is small; the cost of a broken historical record is large.

**Edge case: pre-release artifacts.** A format version under
development (v0.3 during lki 0.3.0) needs its specs, registries and
projections on main for tests to run. They are pre-release until the
release that ships the format is tagged, and become immutable at that
tag, not at merge. Decided in #81.

### Findings before changes

When you find an issue with the current shipped format, **record it
as a finding before proposing any change.** A finding is a GitHub
issue labeled `type:finding`, opened with the Finding issue template.
Each one documents:
- The issue
- Why it matters
- A proposed direction (not commitment)
- Source, as a `source:` label: `scoping`, `projection`, `drafting`, `migration`, `deployment`, `research`, `design`, `implementation`

Put it in the next format version's design milestone (currently
`format v0.3 — Design`). When ~15-30 open findings accumulate there,
that's the signal to start the next version's design work, through
that version's triage issue. Don't fix things one-at-a-time within a
version — batch them.

Findings filed before the move to GitHub keep their F-/P-IDs in the
issue title; `findings/v0.2.md` maps each ID to its issue so citations
in immutable artifacts still resolve. `findings/v0.1.md` is closed
history.

### Migration is per-version

When a format major version bumps (v0.1 → v0.2 → v0.3), every spec
gets a new file with a bumped intent version. The old files stay as
historical record. Consumers can pin to old versions indefinitely.

Never edit old specs in-place. Never delete old versions.

### Spec file naming

In-tree convention is `specs/cli/<intent>/v<N>.0.0.yaml` where the
directory carries the intent name and the filename carries the version.
This differs from the original drafting where files were named
`<intent>_v<N>.0.0.yaml` in a flat directory.

When migrating new specs, follow the in-tree convention from the start.

## Repository layout

```
lki/
├── README.md, LICENSE, CHANGELOG.md, CLAUDE.md, TOOLING.md, DOC_ORGANIZATION.md
├── go.mod                                 # Go module: github.com/playgroundlogic/lki
├── .github/ISSUE_TEMPLATE/                # Issue forms (finding)
│
├── format/v0.<n>/LKI_FORMAT.md            # Format specification per version (immutable once shipped)
├── format/flight-plan/v0.<n>/             # Flight plan format per version (immutable once shipped)
├── contract/v0.<n>/INTEGRATION_CONTRACT.md # Agent integration contract (Surface A) per version (immutable once shipped)
├── specs/cli/<intent>/v<N>.0.0.yaml       # Intent specifications (CLI category), one file per major version
├── projections/<intent>/v<N>.0.0/         # Cedar projections: schema.cedarschema, policies.cedar, pdp-query.yaml
├── types/v0.<n>/                          # Shared type catalog (v0.2: placeholder, inlined in code; v0.3: one file per type version)
├── registries/tools/v0.<n>/               # Tool registry (v0.2: placeholder; v0.3: tools.lki.yaml)
│
├── findings/                              # v0.1.md: closed history; v0.2.md: ID → issue pointer stub
├── migrations/v0.<n>-to-v0.<n+1>.md       # Migration guides per format transition
├── design/                                # Forward-looking design drafts (not yet specs)
├── demo/                                  # End-to-end walkthrough and fixtures
│
├── gauntlet/                              # Public Surface A API: StartSession / ToolManifest / Stoop / ReportUsage / EndSession
├── cmd/
│   ├── cedar-from-lki/                    # Project specs to Cedar artifacts
│   ├── lki-validate/                      # Validate specs against the format
│   ├── lki-migrate/                       # Mechanical migrations between versions (stub)
│   ├── tools-from-lki/                    # Anthropic tool definitions from specs
│   ├── flightplan-compile/                # Flight plan → cast plan
│   ├── gauntlet/                          # Cast runner and quill viewer CLI
│   └── lki-agent/                         # Reference agent (Surface A consumer)
│
└── internal/
    ├── spec/, validate/                   # Parse and validate LKI specs
    ├── projection/, cedar/                # Chapter 9 projection rules and Cedar emission
    ├── toolspec/                          # JSON Schema / tool definitions
    ├── flightplan/                        # Flight plan parse, validate, compile
    ├── cast/, pdp/, agent/                # Cast lifecycle, Cedar PDP wrapper, agent interface
    ├── resolver/, intentstub/             # Intent execution (real and stub)
    ├── mcpserver/                         # Surface A over MCP stdio (gauntlet mcp)
    ├── grammar/                           # v0.3 expression, template and cases parser
    ├── types/                             # v0.3 type and tool registry loader
    └── quill/                             # Audit log entries (Chapter 10)
```

Directories ending in `/v0.<n>/` are versioned. Directories without
version suffix (`design/`, `migrations/`, etc.) hold cross-version docs
that may reference multiple versions.

## Working with versioned artifacts

| Action | Decision rule |
|---|---|
| Adding new spec for new intent | Start at `v1.0.0` for the spec's intent version, but use the **current** format version's `lki_version` |
| Adding new finding | GitHub issue from the Finding template: `type:finding`, `source:`, `priority:`, next format version's design milestone |
| Fixing typo in shipped format | Allowed as infrastructure metadata cleanup (link targets, formatting) — not semantic content |
| Adding clarification to shipped format | NO — create new version with the clarification; bump format major version when ready |
| Adding new capability category | Format-spec-level addition; deferred to next format major version |
| Adding new type | Type registry minor version bump (additive); no format spec change required |
| Adding new tool | Tool registry minor version bump; no format spec change required |
| Fixing a bug in projection rules | Format-spec-level; deferred to next format major version unless purely cosmetic |

## Project tracking

All project status lives on GitHub; the repo holds no plan, status,
progress or TODO files.

- **Board:** [LKI project](https://github.com/orgs/playgroundlogic/projects/4) — Status is Triage / Ready / In progress / Blocked / Done
- **Milestones:** releases of the tooling (`lki 0.x.0 — …`) and format phases (`format v0.N — Design`), plus `Backlog — post-v0.3`
- **Labels:** exactly one `type:` (bug, security, feature, finding, docs, chore), one `priority:` (critical, high, medium, low), one or more `component:`; findings also carry a `source:` label
- **Every issue** gets labels, a milestone and a place on the board. Dependencies use GitHub's blocked-by links; umbrellas use sub-issues.
- **Decisions and progress** are recorded as issue comments. Version triage happens in a per-version triage issue (v0.3: [#73](https://github.com/playgroundlogic/lki/issues/73)).
- **Security defects** are filed as private security advisories, with a sanitized public issue for tracking.

Software releases follow 0.x semver (first release 0.1.0, which
implements format v0.2). Format and intent versions are independent of
the software version.

## Vocabulary

LKI uses two parallel vocabularies that map to the same substrate:

**Technical vocabulary** (in the format spec):
- *Intent* — a single agent-invokable operation
- *Capability* — what an intent needs (network, filesystem, state mutation, etc.)
- *Resolver* — runtime that resolves intents to executable commands via PDP
- *PDP* — Cedar Policy Decision Point
- *Audit entry* — single record of one intent invocation
- *Projection* — derived Cedar artifacts from an LKI spec

**Working vocabulary** (the falconry stack, adopted but not yet
formalized in spec):
- *Eyrie* — control plane (where humans live)
- *Mews* — agent registry (where birds live between flights)
- *Gauntlet* — execution runtime (where the agent perches and runs)
- *Jess* — Cedar policy binding per capability category
- *Swivel* — policy composition / PDP join point
- *Bewits* — Sigstore attestations of agent identity
- *Hood* — agent dormant state; unhood to ready
- *Cast* — one flight; bounded execution with goal, jess set, recall condition
- *Stoop* — single tool invocation; a cast contains many stoops
- *Thwarted stoop* — Cedar-denied tool invocation
- *Quill* — single audit log entry (not "pawprint" — that was an error)
- *Lure* — eval harness
- *Quarry* — structured goal (≠ prompt; quarry is contract, prompt is briefing)
- *Falconer* — human operator
- *Austringer* — privileged operator (policy author) — under review; obscure term
- *Yarak* — agent ready state — under review; falconry-niche

Use working vocabulary in prose, design docs, and the README. Use
technical vocabulary in format specs, intent specs, and code. They
don't need to be unified.

Strategic positioning: the falconry framing is "partnership under
known terms" — Cedar policies are constitutive of the relationship,
not restraints on a manipulator. This inverts the OpenHands/OpenClaw
defensive framing. Demo target: "a real OpenClaw that just can't
wreck your filesystem or blithely give out your SSN."

## Integration architecture

LKI is the substrate in the middle — between policy engines below and agent
frameworks above. It depends on neither.

**Integration contract (Surface A):** the `gauntlet` package exposes five
operations (`StartSession / ToolManifest / Stoop / ReportUsage / EndSession`).
Any agent framework calls these to get policy enforcement, budget enforcement
and audit. Plans and executors are public types (`LoadPlan`, `Executor`), and
`examples/adapter` is a separate module that must build against `gauntlet`
alone; CI fails if an internal type leaks into the contract. The LKI module
ships no framework integration — framework adapters live in the framework's
own repository and import LKI, not the other way around.

**Integration tiers:**
- **Tier 1 (deep):** Framework-native components (LKIAgent + CedarMiddleware in
  the agenkit repo). Routes all agent behavior through LKI, not just tool calls.
- **Tier 2 (interceptor):** Thin adapter replacing framework tools with LKI-backed
  tools that call `Stoop`. Suitable for any Go-based framework.
- **Tier 3 (MCP):** LKI gauntlet exposed as an MCP server. Zero-adapter for any
  MCP-capable framework. Guard mode is the clean fit.

See [contract/v0.1/INTEGRATION_CONTRACT.md](contract/v0.1/INTEGRATION_CONTRACT.md) for the full contract specification.

**Reference agent:** `cmd/lki-agent` is the minimal reference agent — the
executable specification of what conforming to Surface A looks like. It is
permanently minimal (no middleware, no memory); framework adapters read it to
understand the contract and build their own.

## Companion projects

LKI lives in an ecosystem of related Playground Logic projects:

- **agenkit** — the agent runtime. LKIAgent + CedarMiddleware are the Tier 1 integration; built in the agenkit repo targeting the Surface A contract.
- **attest** ([github.com/provabl/attest](https://github.com/provabl/attest)) — compliance compiler with Cedar runtime enforcement. Shares architectural DNA with LKI (Cedar projection patterns, policy templates).
- **queryabl** ([github.com/playgroundlogic/queryabl](https://github.com/playgroundlogic/queryabl)) — coordinate-native data platform. LKI's quill log is natural input; gap not yet bridged.
- **endless** — temporal/episodic memory for agents. LKI provides single-invocation quills; endless provides cross-time persistence.

Cross-project conventions: Apache 2.0, Go-first for runtime, YAML for
specs, semver everywhere, immutability discipline for versioned artifacts.

## What is explicitly out of scope

To prevent scope creep:

- **Tool-SI training** is not required for LKI to function. It's a
  future optimization for high-volume intents where measurement
  justifies the training cost. Foundation models consume LKI specs
  directly. Don't propose Tool-SI integration as part of any v0.x
  release; it's separate work, downstream.
- **Multi-cloud capability variations.** LKI specs describe operations,
  not cloud-specific variations. If an intent has cloud-specific
  behavior, that's an implementation detail captured in the
  `implementation:` section, not a format concern.
- **Cross-language SI variants.** Aspirationally interesting; not v0.x.
- **Runtime budget enforcement subtleties** beyond Cedar binary Allow/Deny.
  Deferred to v0.3 (F-034). Hard bounds work today.
- **Distributed and multi-host operations.** Deferred to future (P-006).
- **Composition of intents** (one intent that invokes others). Each
  composed operation is its own intent in v0.x; explicit composition
  deferred.

If a request would expand scope beyond the above, surface that
explicitly rather than just implementing — the project benefits from
being narrow.

## Working tone

The project is engineered. Prose is concrete, evidence-driven, candid
about limitations. Avoid marketing language; avoid hedging that
obscures actual claims; avoid bullet point lists where prose conveys
the same content better.

When in doubt, write less. The format spec is dense by necessity; most
documentation should be lighter than the spec. Tables and structured
formatting are fine when they convey relationships that prose
obscures.

For commit messages, the convention is short imperative summary
followed by paragraphs of context. Example from the v0.2 cross-ref
cleanup:

```
Fix cross-reference link targets to use in-tree paths

The v0.2 corpus was originally drafted in a flat directory; cross-references
between documents used the flat filenames. When organizing into the repo's
directory structure, link targets needed updating to reflect the in-tree
layout. Display text retains the original filenames for historical context;
only link targets are updated.

Affected files: 4
```

## When to update this file

This file evolves as project conventions evolve. Edit it when:
- A discipline rule changes (rare)
- A new top-level project component is added
- A vocabulary term is added or retired
- A significant repository layout change happens
- Scope is explicitly added or removed

Don't edit this file for transient state (specific findings count,
specific sprint goals, etc.) — that lives in GitHub issues and
milestones.

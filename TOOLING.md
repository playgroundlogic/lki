# Tooling

This document describes the Go tooling that consumes LKI
specs. Tools are referenced by name in the format specification
(Chapter 15.7); this document covers their structure, conventions,
and dependencies.

## Overview

| Tool | Purpose |
|---|---|
| [`cedar-from-lki`](cmd/cedar-from-lki/) | Project LKI specs to Cedar schema + policy templates |
| [`lki-validate`](cmd/lki-validate/) | Validate LKI specs against the format specification |
| [`lki-migrate`](cmd/lki-migrate/) | Apply mechanical migrations between format versions (not implemented) |
| [`flightplan-compile`](cmd/flightplan-compile/) | Compile flight plans to cast plans |
| [`tools-from-lki`](cmd/tools-from-lki/) | Emit Anthropic tool definitions from specs or cast plans |
| [`gauntlet`](cmd/gauntlet/) | Run a cast with a scripted agent; view quill logs |
| [`lki-agent`](cmd/lki-agent/) | Reference agent: drives Claude through Surface A |

The public Go API is the [`gauntlet`](gauntlet/) package (Surface A).
A Tool-SI training-data extractor is out of scope until Tool-SI is
justified by measurement (see CLAUDE.md). Open work on each tool is
tracked in GitHub issues by `component:` label.

## Repository layout

Standard Go monorepo:

```
lki/
├── go.mod                     # Module: github.com/playgroundlogic/lki
├── go.sum
├── gauntlet/                  # Public Surface A API
├── cmd/                       # Binaries, one per tool
│   ├── cedar-from-lki/  lki-validate/  lki-migrate/
│   ├── flightplan-compile/  tools-from-lki/
│   └── gauntlet/  lki-agent/
└── internal/                  # Non-public shared logic
    ├── spec/  validate/       # Parse and validate LKI specs
    ├── projection/  cedar/    # Chapter 9 projection rules; Cedar emission
    ├── toolspec/              # JSON Schema and tool definitions
    ├── flightplan/            # Flight plan parse, validate, compile
    ├── cast/  pdp/  agent/    # Cast lifecycle; Cedar PDP wrapper; agent interface
    ├── resolver/  intentstub/ # Intent execution (real and stub)
    ├── mcpserver/             # Surface A over MCP stdio; no SDK dependency
    ├── grammar/               # v0.3 grammars: parse, check, evaluate, render
    ├── types/                 # v0.3 type and tool registry loader
    └── quill/                 # Audit log entries (Chapter 10)
```

Additional internal packages get added as needed by their consumer tools:
- `internal/grammar` — interpolation and expression parsing (when used)
- `internal/migrate` — migration logic (when `lki-migrate` is written)

The `internal/` directory is Go convention for packages not intended
for external import. The format itself is the public interface;
consumers use the YAML specs directly, not the Go types.

## Conventions

**Language and version:** Go 1.23.

**Dependencies:** Minimize external dependencies. Current set:
- `gopkg.in/yaml.v3` — YAML parsing (specs, flight plans, cast plans)
- `github.com/cedar-policy/cedar-go v1.6.1` — Cedar authorization engine
  (used in `internal/pdp` for the PDP wrapper)
- `github.com/anthropics/anthropic-sdk-go v1.44.1` — Anthropic SDK types
  (used in `internal/toolspec`, `cmd/tools-from-lki` and `cmd/lki-agent`)

Future deps to consider when needed:
- A higher-fidelity YAML library if comment preservation becomes required for `lki-migrate`

**Determinism:** All tools produce byte-identical output for identical
input. Cedar emission orders by alphabet within each category. Schema
emission groups by entity type then by action type. Policies are emitted
in declared order.

**Errors:** Tools return non-zero on any error. Validation tools
distinguish errors (non-zero) from warnings (zero exit, warning output).

**Testing:** The committed projections at `projections/{intent}/v2.0.0/`
serve as golden files. Test cases run each tool against its inputs and
compare output to the committed artifacts. Deviation is a test failure.

For `lki-validate`, test fixtures include intentionally-broken specs
under `cmd/lki-validate/testdata/`.

**Building:**

```
go build ./...
```

Binaries land in `./cmd/<tool>/<tool>` by default; the build system can
be enhanced later if needed.

## Out of scope for tooling

- **A spec-parsing library API.** The format is the public interface,
  not the Go types. External consumers that want to read specs parse
  YAML directly; projection can be reimplemented from the rules. The
  one public Go API is the `gauntlet` package (Surface A), for agent
  frameworks.
- **A daemon or persistent service.** The tools are batch CLI
  utilities; an MCP server is planned work ([#57](https://github.com/playgroundlogic/lki/issues/57)).
- **Spec authoring assistance.** `lki-validate` checks shape; it doesn't
  help write specs. Authoring is a manual / IDE / Claude Code activity.
- **Cedar evaluation in the projection tools.** `cedar-from-lki`
  produces Cedar; evaluation happens in the cast runtime
  (`internal/pdp`, via cedar-go).

## When to split into multiple repos

The current monorepo arrangement is appropriate while:
- Tools and format co-evolve closely
- Tools have shared internal packages
- Release cadence is roughly synchronized

If a single tool grows to require its own release cycle (independent
versioning, separate downstream consumers, distinct security profile),
that's the signal to extract it. Don't split prematurely.

The format spec itself stays in this repo regardless; it's the source
of truth, not a tool.

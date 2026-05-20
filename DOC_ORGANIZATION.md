# Documentation Organization

This document describes how the repo's documentation is organized, what
each directory is for, and the lifecycle docs move through. Read this
when you're about to add a new document and aren't sure where it goes,
or when the repo's docs start feeling disorganized and you want to know
the principles.

For working in the repo more broadly, see [CLAUDE.md](CLAUDE.md).

## Top-level directory taxonomy

The repo has three categories of documents, organized by their
relationship to versioning and immutability:

**Versioned and immutable** (per the discipline in CLAUDE.md):
- `format/v0.<n>/` — format specifications
- `specs/cli/<intent>/v<N>.0.0.yaml` — intent specs
- `projections/<intent>/v<N>.0.0/` — Cedar projections from those specs
- `types/v0.<n>/` — shared type catalog (currently placeholder)
- `registries/tools/v0.<n>/` — tool registry (currently placeholder)

These are the project's contractual artifacts. Once a version ships,
its files are immutable except under the infrastructure-metadata
carve-out (see CLAUDE.md discipline rules).

**Cross-version and open** (accumulate over time, close per version):
- `findings/v0.<n>.md` — open while the format version is current,
  closed and archived when the next version ships
- `migrations/v0.<n>-to-v0.<n+1>.md` — created when the corresponding
  format transition is designed
- `decisions/v0.<n>-triage.md` — created when the format transition
  triage is performed

These document the project's evolution. They're versioned but their
relationship to format versions is different — findings open during
one version and close when the next ships; migrations and triages
document specific transitions.

**Forward-looking and freely revisable:**
- `design/` — design drafts, sketches, goalposts, forward-looking
  proposals. Nothing here is immutable; everything is subject to
  revision until it graduates to one of the contractual locations.

## The design/ directory in detail

`design/` is where work-in-progress lives. As the project grows, this
directory accumulates the most documents, so it deserves its own
naming conventions.

### Current naming patterns

**LKI-format-version-specific design** (preparing v0.3):
- `v0.<n>-<feature-name>.md` — e.g. `v0.3-compute-breach-handling.md`,
  `v0.3-filepath-observed-attributes.md`

The version prefix groups all the design work targeting a specific
format version, making it easy to see what v0.3 will include.

**Cross-version design** (concept work that may span versions):
- `<feature-name>-goalpost.md` — target sketch for a major capability,
  used as a scoping tool (e.g. `flight-plan-goalpost.md`)
- `<feature-name>-format-draft.md` — formalized spec proposal not yet
  ready for `format/` (e.g. `flight-plan-format-draft.md`)
- `<feature-name>-<artifact-type>.md` — other working documents tied
  to a feature area

### When to use subdirectories

The current convention is flat `design/` with prefix-based grouping.
Migrate to subdirectories (`design/v0.3/`, `design/flight-plan/`)
when there are roughly 10+ files in `design/` AND the prefixes
naturally cluster — when both conditions are true, the subdirectory
adds navigation value.

Currently: 4 files in `design/`. Flat is fine.

### Cross-referencing between design/ and findings/

The established pattern: short summary in `findings/v0.<n>.md`,
detailed design in `design/v0.<n>-<feature-name>.md`.

Findings reference the design doc:
```markdown
### F-034: Compute capability breach handling
**Detailed design:** [../design/v0.3-compute-breach-handling.md](../design/v0.3-compute-breach-handling.md)
**Description:** [summary here]
```

Design docs reference back to the finding they elaborate:
```markdown
**Tracks:** F-034 in [../findings/v0.2.md](../findings/v0.2.md)
```

Both directions of the link should be maintained. If you write a
design doc, add the back-reference to its finding. If a finding
gains a detailed design doc, update the finding entry.

## The lifecycle: scratch → design → format

Documents move through three stages:

**Stage 1: Scratch.** Quick notes, working drafts, anything
exploratory. Often lives in `design/` as a `-goalpost.md` or
`-sketch.md`. No structure required; just enough to capture the
thinking.

Example: `design/flight-plan-goalpost.md` started as design-thinking
about what the user surface should look like. Not a spec; just a
target sketch.

**Stage 2: Design draft.** Structured proposal that the implementation
can target. Lives in `design/` as a `-draft.md` or
`-<feature>.md`. Has clear structure, defined scope, explicit
deferrals. Revisable based on implementation feedback.

Example: `design/flight-plan-format-draft.md` is the structured
proposal a compiler implementation can target. Still revisable.

Example: `design/v0.3-compute-breach-handling.md` is the structured
design for one v0.3 feature, ready to inform format spec writing
when v0.3 design begins formally.

**Stage 3: Contractual artifact.** Lives in the versioned immutable
directories: `format/`, `specs/`, `projections/`, `types/`,
`registries/`. Subject to the immutability discipline.

Example: `format/v0.2/LKI_FORMAT.md` is the v0.2 format spec. Frozen.

The transition from Stage 2 to Stage 3 is "graduation" — it happens
when:
- The design has been exercised against implementation (not just
  reviewed in isolation)
- Real edges and ambiguities have been surfaced and resolved
- The version it belongs to is shipping
- The document goes into the appropriate versioned directory under
  the immutability discipline

Don't graduate prematurely. A draft that hasn't been implemented
against often contains errors that only show up when code is
written. Graduate after the design has been tested by
implementation.

## File naming conventions

Concrete naming rules to follow:

- Use lowercase with hyphens, not underscores or camelCase
  (e.g., `flight-plan-goalpost.md`, not `Flight_Plan_Goalpost.md`)
- For format-version-specific docs in `design/`, use the prefix
  `v0.<n>-` (e.g., `v0.3-compute-breach-handling.md`)
- For feature-area docs that span versions, use the feature name as
  prefix (e.g., `flight-plan-goalpost.md`, `flight-plan-format-draft.md`)
- For findings, the file is `v0.<n>.md` (the open one), and old
  findings archive to `v0.<n>-to-v0.<n+1>.md` when the next version
  ships
- For migrations, the file is `v0.<n>-to-v0.<n+1>.md`
- For decisions, the file is `v0.<n>-triage.md` (the v0.<n-1>-to-v0.<n>
  triage)

## When to create a new doc vs extend an existing one

Three patterns:

**New finding (extend findings/v0.<n>.md):**
- A new issue with the current format
- A new design insight surfaced during implementation or design work
- A new pending category to track

Add the finding to the open `findings/v0.<n>.md`. Don't create a
separate file per finding.

**New design doc (create design/<name>.md):**
- A finding whose resolution requires substantial design work
  (multiple architectural decisions, multiple alternatives to
  consider, etc.)
- A new feature area that hasn't been sketched yet
- A draft specification for something not yet in format/

Create the file with the appropriate naming convention. Link from
the corresponding finding (if any). Link back to the finding from
the design doc.

**Extend an existing design doc:**
- The new content is a deepening of existing material in the doc
- The new content is a section the doc was always going to need
- The new content is closely related to existing content and
  separating it would create navigation overhead

The bias is toward extending unless the new content really is a
distinct concern. Many small docs are harder to navigate than one
substantial doc with internal structure.

## Cross-referencing patterns

Patterns that have proven useful:

**Findings → Design docs:** as described above.

**Design docs → Format spec chapters:** when a design doc proposes
changes to a specific chapter, reference the chapter explicitly
in both the design and the finding:
```markdown
[../format/v0.2/LKI_FORMAT.md](../format/v0.2/LKI_FORMAT.md) Chapter 7.7.4
```

**Design docs → Other design docs:** when one design depends on
another (e.g., v0.3 work for compute breach handling depends on
budget service architecture from another design):
```markdown
**Depends on:** [v0.3-budget-service.md](v0.3-budget-service.md)
```

**Findings → Other findings:** "Companion findings" pattern at the
end of each finding lists related findings, especially clusters
(F-036/F-037/F-042 in F-043, F-038/F-044 in F-045).

**Specs → Format spec chapters:** intent specs don't directly
reference chapters, but their structure (every required field,
every capability declaration) maps to format spec chapters.

## Outside the version-specific structure

A few documents live at the repo root and are repo-wide rather than
version-specific:

- `README.md` — project elevator pitch (placeholder; Maya rewrites)
- `LICENSE` — Apache 2.0
- `CLAUDE.md` — orientation for Claude (Code or otherwise)
- `TOOLING.md` — Go tooling conventions and structure
- `DOC_ORGANIZATION.md` — this file
- `go.mod` — Go module declaration
- `.gitignore`

These are conventions and infrastructure that don't have a natural
version. They evolve as the repo evolves; they're not subject to
the per-version immutability discipline (though their evolution
should be deliberate and documented in commit messages).

## When to update this document

Edit this file when:
- A new top-level directory is added with a clear purpose
- A naming convention changes
- A lifecycle stage is added (e.g., a Stage 0 for very-early
  brainstorming, or a Stage 4 for "graduated and shipped" tracking)
- The cross-reference patterns evolve
- Subdirectory thresholds change (currently flat, will migrate when
  ~10 files in a directory)

Don't edit this file for transient state (specific file lists,
counts of design docs, etc.). The document describes patterns;
the actual file inventory is browsable in the directories.

## Companion documents

- [CLAUDE.md](CLAUDE.md) — orientation, discipline rules, vocabulary
- [TOOLING.md](TOOLING.md) — Go tooling conventions
- [format/v0.2/LKI_FORMAT.md](format/v0.2/LKI_FORMAT.md) Chapter 15 — format evolution discipline

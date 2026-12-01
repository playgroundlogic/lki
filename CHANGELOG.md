# Changelog

All notable changes to the LKI tooling are documented here. The format
follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and
releases use 0.x [semantic versioning](https://semver.org/).

Software versions are independent of the LKI format version and of
intent spec versions. Each release states which format version it
implements.

## [Unreleased]

### Added
- Format 0.3 sessions and specs use `internal/grammar` (#152).
  - `internal/semantics` compiles a v0.3 spec's capability `required_if` expressions and field templates against the registries, and evaluates them per stoop. `required_if` fails closed, runtime values are checked against their declared types, and lists expand in paths.
  - A v0.3 cast compiles its pinned specs at session start.
  - `lki-validate` reports v0.3 grammar problems as errors.
  - On every documented example of the shipped specs, the v0.3 evaluator builds exactly the same policy queries as the frozen v0.2 code. Format 0.2 code paths are unchanged.
- Audit schema 0.3 for format 0.3 sessions (#159).
  - Entries carry `session_mode` and a `prev_entry_id` hash chain, and the summary records `entry_count`.
  - Allowed stoops write a decision entry, fsynced before the command runs, then an `execution` entry. A failed write fails the stoop, so nothing runs unaudited.
  - `quill.VerifyChain` and `gauntlet quills --verify` report `ok`, `incomplete`, `broken` (with the line) or `unchained`.
  - Guard sessions can continue a previous log (`SessionConfig.PreviousLog`), and the chain carries across.
  - Format 0.2 sessions write schema 0.2 entries, byte-identical to before.
- v0.3 type and tool registries (#156, #78):
  - `types/v0.3/` has FilePath@1.1.0 and URL@1.1.0, with the new observed attributes, plus Duration, Bytes, Regex, and the GitRepository and Host entities.
  - `registries/tools/v0.3/tools.lki.yaml` gives each tool's executable, end-of-options support, version probe, and GNU/BSD variants and features.
  - `internal/types` loads them, rejects unknown fields, and provides a grammar `Env` that resolves attributes and methods through the type files.
  - `lki-validate` resolves v0.3 specs' type and tool references against the registries (`--registry-dir`, `LKI_REGISTRY_DIR`). v0.2 specs are checked as before.
- `internal/grammar`, the reference parser for the v0.3 grammars (`design/v0.3-grammar.md`). It covers expressions, with type checking, enum literals and fail-closed evaluation; strict interpolation templates, with `{{ }}` escapes and partial interpolation; uniform `cases:`; and `parameter_mapping` `for_each` iteration. It has positioned errors, has no dependency, and is fuzz-tested. No v0.2 code path uses it. (#151)

### Changed
- Specs are selected by format version. Several versions of an intent can sit side by side under `specs/cli/` (v2.0.0 at format 0.2, v3.0.0 at format 0.3). `flightplan-compile` uses the latest intent version at the plan's `requires_lki_version`. A cast runs exactly the versions its plan pins, and the resolver executes those same versions. `cedar-from-lki` projects every supported format unless `--format-version` is given. `tools-from-lki` gains `--format-version`, and with `--cast-plan` resolves the plan's pinned versions. Compiling a format-0.2 flight plan is byte-identical to before; golden cast plans guard this. (#150)

## [0.2.2] - 2026-12-01

Security patch. Implements LKI format v0.2, flight plan format v0.1 and
integration contract v0.1, unchanged.

**Correction to 0.2.0 and 0.2.1:** those releases said intent commands
run in an OS sandbox. They did not. The sandbox was never applied to
commands the resolver built (#143), so in those versions every stoop
ran with only policy-time enforcement. GHSA-v34c-5rq6-vp36 is corrected
to match.

### Security
- The execution sandbox now applies to resolver commands. Since 0.2.0 the resolver built commands with a bare executable name (`sh`, `cat`), and the sandbox wrapper accepts only absolute paths, so `LKI_SANDBOX=auto` ran every stoop unsandboxed and `require` would have refused them all. The executable is now resolved to its absolute path before wrapping, and an end-to-end test through `Resolver.Execute` with `LKI_SANDBOX=require` checks that writes outside the workspace and reads under `$HOME` are denied.

## [0.2.1] - 2026-11-30

Security patch for 0.2.0. Implements LKI format v0.2, flight plan format
v0.1 and integration contract v0.1, unchanged from 0.2.0.

### Security
- Advisory fixed in this release: GHSA-v34c-5rq6-vp36.
- Protect Git metadata in the workspace from agent writes, and disable Git callbacks when the resolver runs git. (#138, #141)

## [0.2.0] - 2026-11-30

The integration surface. Implements LKI format v0.2, flight plan format
v0.1 and integration contract v0.1; the last two ship with this release
and are immutable from it.

This is the first release in which Surface A, package
`github.com/playgroundlogic/lki/gauntlet`, is usable from outside the
module. The contract (`contract/v0.1/INTEGRATION_CONTRACT.md`) specifies
it. On 0.x a minor release may change that API; any change is recorded
here and in a new contract version.

### Added
- Flight plans: `abort_on.thwarted_stoop` rule lists (`match` a Cedar action, `then: abort | continue`) are defined and enforced. A thwart no rule matches aborts. (#60)
- `cedar-from-lki --check` exits non-zero when a committed projection differs from what the specs produce, and `--diff` prints the difference. CI runs `--check` on `specs/cli`. (#63)
- Flight plans: `scope.mode: read_only` limits the workspace to reads. The compiler omits intents that write, delete, execute or mutate state, and the tenant template forbids `Filesystem::Write`, `Filesystem::Delete` and `Filesystem::Execute`. `read_only` with `scope.git` is a validation error. (#10)
- Flight plans: a relative `scope.workspace` or `scope.git.repo` resolves against the plan file's directory. `flightplan-compile --workspace <dir>` replaces the declared workspace (and a `git.repo` naming the same directory) and records it as `compiled_from.workspace_override`; the demo uses it instead of a `sed` edit. (#15)
- `flightplan-compile` runs the draft's remaining validation rules and prints warnings on stderr (they were dropped unless `--strict` turned them into errors). It warns about an unverified `bird` and `falconer` (no registry yet), a missing workspace, unregistered `scope.process.permit` tools and `tokens: unlimited`. It rejects a workspace that isn't a directory, a `git.repo` outside a git repository, and `git.push: true` without an outbound permit covering the remote read from the repository's config. (#61)
- The resolver evaluates Chapter 8.4 version constraints. `requires` in §8.4.1 form rules out an implementation whose tool reports an older version, so selection falls through to the next one or fails with the versions it found. `tested_against` yields an "untested for this version" warning on the selection. A constraint outside §8.4.1, or a tool with no `--version`, warns instead of rejecting. Version probes are cached per tool path and time out after 5 seconds. (#14)
- Falconer recall. Ctrl-C or SIGTERM during `gauntlet cast` or `lki-agent` ends the cast with recall reason `explicit` and writes the `cast_summary` quill (it used to exit with no summary), then exits 130. `gauntlet recall --cast <id>` recalls a running cast from another terminal before its next stoop. A plan with `abort_on.explicit: false` ignores `gauntlet recall`, and an interrupt records `interrupted`. Surface A gains `Session.InterruptReason` and `RecallInterrupted`. (#65)
- Guard mode for Surface A. `flightplan-compile --guard` compiles a guard plan: a flight plan's scope and falconer with no quarry, budget or recall. `StartSession` on a guard plan policy-checks and quills every stoop and never recalls the session. Guard quill entries have no `cast_id` and carry `principal.session_id` and the label `mode:guard`. `EndSession` records `session_ended`. `Cast.Run`, `gauntlet cast` and `lki-agent` refuse guard plans. (#56)
- `gauntlet mcp --plan <plan>` serves a Surface A session as an MCP server over stdio (`initialize`, `ping`, `tools/list`, `tools/call`), with no new dependency. Thwarted and rejected calls are tool errors naming the reason and policies. A recalled cast fails every later call with the recall reason. Guard plans are the intended input. (#57)
- Flight plan format v0.1 ships as `format/flight-plan/v0.1/FLIGHT_PLAN_FORMAT.md` and is immutable from this release. It graduated from the design draft, which is now a pointer, and corrects the draft where it disagreed with the compiler: the cast plan's `cedar_policies` shape, the intent audit lists, how token and currency budgets are enforced, and the reserved `budget.cost`, `git.push`, `commit_only` and `network.inbound`. Cast plans record `compiled_from.flight_plan_version`. (#62)
- The agent integration contract ships as `contract/v0.1/INTEGRATION_CONTRACT.md` and is immutable from this release. It covers Surface A's five operations as exported by `gauntlet`, cast and guard modes, adapter responsibilities, how sessions end, audit identity and the MCP projection. The design draft is now a pointer. (#59)

### Changed
- `gauntlet cast` is documented as the scripted test harness; `lki-agent` is the LLM-driven runner. (#66)
- Surface A is usable from other modules. `SessionConfig.Plan` is a public `*gauntlet.Plan` (`LoadPlan`, `ParsePlan`, with `Bird`, `Quarry`, `Falconer`, `Budget` accessors) and `SessionConfig.Executor` is the public `gauntlet.Executor` interface (`ExecResult`, `NewResolverExecutor`, `NewStubExecutor`). `examples/adapter`, a separate module built in CI, drives a session through exported identifiers only. (#55)

### Fixed
- Tool schemas no longer require parameters that have a default; the required set matches the resolver's. (#67)
- `lki-validate` reports spec files skipped for their `lki_version`: an error when named explicitly, a warning for unknown versions, and a count of known-older files. `cedar-from-lki` warns when a spec gets no projection for this reason. (#64)
- `flightplan-compile --output` help and README say it sets the cast plan file, not the agent's workspace. (#16)

### Security
- Intent commands run in an OS sandbox derived from the intent spec and workspace (F-051). Writes are confined to the workspace when the intent writes, plus a private temp directory. Network is denied unless the intent declares it. Reads under `$HOME` are denied except the workspace, the tool and git's configuration. The sandbox is `sandbox-exec` on macOS and Landlock on Linux, with no new dependency. `LKI_SANDBOX=auto|require|off` selects the mode; the default is `auto`. (#12)

## [0.1.0] - 2026-11-30

First release. Implements LKI format v0.2.

### Added
- LKI format v0.2 specification, and the seven v2.0.0 CLI intent specs (v1.0.0 kept for pinning)
- Generated Cedar projections for all seven v2.0.0 intents
- `cedar-from-lki`, `lki-validate`, `tools-from-lki`, `flightplan-compile`
- Cast runtime: Cedar PDP enforcement, quill audit log, recall
- `gauntlet` package (Surface A), `gauntlet` CLI with quill viewer, and the `lki-agent` reference agent
- Real resolver execution in `lki-agent` and `gauntlet cast`
- `--version` on all seven commands reports the tool and format versions
- Project tracking on GitHub: findings are issues; the Finding issue form
- `quill.EntryID` / `VerifyEntryID` and committed entry_id test vectors
- Budget enforcement: Surface A gains `ReportUsage`. The gauntlet sums reported usage against the plan's token or currency budget and recalls with `budget_exhausted`. `lki-agent` reports every response's usage and prices currency budgets from a built-in list-price table. The cast summary quill records usage and the budget.

### Security
- Advisories fixed in this release: GHSA-vxcq-m95m-ppxm, GHSA-g3h7-f86v-685p, GHSA-4xj3-f78x-q6wr, GHSA-5f4v-238q-vv74, GHSA-qjcm-j2j8-5j48.
- Isolate resolver argument values from command syntax and preserve paths containing spaces.
- Enforce declared resolver constraints and reject unknown rules.
- Apply spelling-sensitive path constraints before canonicalization. Perl-mode
  validation accepts Go-compatible patterns plus bounded lookarounds and atomic
  groups. Other PCRE constructs fail validation.
- Use canonical URLs for policy and execution, observe Git state, and authorize each commit path.
- The PDP fails closed: a `forbid` whose condition can't be evaluated, for example because it reads an absent attribute, now denies. Cedar would otherwise skip it and let a `permit` decide.

### Changed
- `lki-agent --provider bedrock` reaches Claude through Amazon Bedrock: `bedrock-runtime` with inference-profile model IDs by default, or Claude in Amazon Bedrock (Mantle) with `--bedrock-endpoint mantle`. Currency budgets on Bedrock need explicit prices. Casts open with a user turn, assistant turns (thinking blocks included) are replayed verbatim, `max_tokens` is 16,000, and a refusal ends the cast with `model_refusal`. The demo flight plan and fixtures declare `claude-sonnet-5-5`.
- Quill `entry_id` is the SHA-256 of the entry's RFC 8785 canonical JSON with `entry_id` excluded. Previously the hash covered an empty `entry_id` field and HTML-escaped strings. IDs in logs written before this change do not verify. The format's §10.2 still says canonical YAML; the change of wording is #100.
- `lki-agent` runs the model named by the cast plan's `bird`. `--model` is an override, and it warns when it differs from the bird. Quill entries and the Cedar principal carry `bird:<id>` and `model:<id>` labels.

[Unreleased]: https://github.com/playgroundlogic/lki/compare/v0.2.2...HEAD
[0.2.2]: https://github.com/playgroundlogic/lki/compare/v0.2.1...v0.2.2
[0.2.1]: https://github.com/playgroundlogic/lki/compare/v0.2.0...v0.2.1
[0.2.0]: https://github.com/playgroundlogic/lki/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/playgroundlogic/lki/releases/tag/v0.1.0

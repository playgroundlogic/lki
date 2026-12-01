# LKI Integration Contract — v0.1

**Contract version:** `0.1`
**Implemented by:** Go package [`github.com/playgroundlogic/lki/gauntlet`](../../gauntlet/) in lki 0.2.x
**Status:** Shipped with lki 0.2.0. Immutable: corrections and extensions go in a new version.

This document specifies how an agent framework integrates with LKI: what
LKI exposes (Surface A), what a framework adapter must do, how the two
session modes behave, and how sessions end. The Go API is normative. The
MCP server (§7) is a projection of it, and so is any future
out-of-process protocol.

The words MUST, MUST NOT, SHOULD and MAY are used as in RFC 2119.

## 1. Principle

LKI is the substrate between agent frameworks and policy engines, and it
depends on neither. The dependency arrow points one way: a framework's
adapter imports LKI; LKI imports no framework and hosts no framework
adapter. Adapters live in the framework's own repository. The lki module
ships the contract, a minimal reference consumer (`cmd/lki-agent`), and a
zero-adapter MCP server (`gauntlet mcp`).

## 2. Sessions and modes

A **session** is one run of an agent under LKI. Every tool call the agent
makes during the session is a **stoop**: it is policy-checked, executed
if allowed, and recorded as one quill entry (LKI format v0.2,
Chapter 10).

The plan passed to `StartSession` decides the mode:

| Mode | Plan | Lifecycle |
|---|---|---|
| Cast | A cast plan compiled from a flight plan (`flightplan-compile`) | Bounded: quarry, stoop limit, timeout, budget and recall conditions. The session ends when the agent finishes or a recall condition fires. |
| Guard | A guard plan (`flightplan-compile --guard`, [flight plan format v0.1](../../format/flight-plan/v0.1/FLIGHT_PLAN_FORMAT.md) "Guard plans") | Unbounded: every stoop is checked and quilled, and the session is never recalled. It ends when the framework ends it. |

Both modes enforce the same Cedar policies, compiled from the plan's
scope with the same safety floor.

## 3. Surface A: what LKI exposes

Five operations. A `Session` is not safe for concurrent use: an adapter
MUST serialize calls on one session.

```go
func StartSession(cfg SessionConfig) (*Session, error)
func ToolManifest(s *Session) []ToolDefinition
func Stoop(s *Session, intentName string, params map[string]any) (StoopOutcome, error)
func ReportUsage(s *Session, u Usage) (RecallReason, error)
func EndSession(s *Session, reason RecallReason) (SessionSummary, error)
```

### 3.1 StartSession

`SessionConfig.Plan` is required; obtain it with `LoadPlan(path)` or
`ParsePlan(data)`. Other fields:

| Field | Meaning |
|---|---|
| `SpecsDir` | LKI specs directory (default `./specs/cli`) |
| `QuillDir` | Quill log directory (default `.lki/quills`); the log is `<QuillDir>/<id>.jsonl` |
| `CastID` | Session ID override (default: random; guard sessions are prefixed `guard-`) |
| `Executor` | Runs authorized intents (§3.6); default: the stub executor, which has no side effects |
| `Model` | The model the agent runs, recorded in every quill entry as the principal label `model:<id>` |
| `Now`, `Verbose` | Test clock; print one summary line per stoop to stdout |

`StartSession` loads the plan's policies and the specs, opens the quill
log and starts the session clock (the cast timeout). It returns an error
when the plan is missing or invalid; no session exists in that case.

### 3.2 ToolManifest

Returns one `ToolDefinition` per intent the plan allows: `Name` (the
intent), `Description`, and `InputSchema` (a JSON Schema object). The
adapter translates these into the framework's tool format and MUST NOT
offer the agent LKI-backed tools that aren't in the manifest.

### 3.3 Stoop

Submits one tool call. The adapter MUST route every invocation of an
LKI-backed tool through `Stoop`. `Stoop` returns an error only for misuse
(the session has ended) or an internal failure. Policy denials,
rejected inputs and failed executions are outcomes, not errors.

In order, a stoop:

1. In cast mode, refuses the call when the session has already met a
   recall condition (a `gauntlet recall` request, an exhausted budget,
   or the timeout). The outcome is `Thwarted` and `Recalled`; no stoop
   is counted and no quill entry is written.
2. Counts the stoop. An intent the session doesn't know is `Thwarted`;
   inputs that fail the intent's raw constraints are `Rejected`.
3. Canonicalizes path parameters once, so policy and execution see the
   same paths. It then evaluates the Cedar policies for every
   capability the call needs. Any denial is `Thwarted`, with the
   determining policy IDs. Parameters that can't be resolved into a
   policy request are `Rejected`.
4. Executes an allowed call through the session's executor. An
   execution failure is `Allowed` with `ExecutionError` set.
5. Writes the quill entry, then checks recall: the plan's
   `thwarted_stoop` rules and the stoop limit. In guard mode none
   apply.

`StoopOutcome`:

| Field | Set when |
|---|---|
| `Decision` | Always: `Allowed`, `Thwarted` (policy denied) or `Rejected` (inputs refused before policy; not a thwart) |
| `Result` | `Allowed`: the intent's output |
| `ExecutionError` | `Allowed` but execution failed. Report it to the model as a failed tool call. |
| `ThwartReason`, `ThwartPolicies` | `Thwarted` |
| `RejectReason` | `Rejected`: says how to correct the call |
| `SessionStatus`, `RecallReason` | `Recalled` and the reason when this stoop ended the cast; otherwise `Running`. Always `Running` in guard mode. |

### 3.4 ReportUsage

LKI sees stoops, not model calls, so the adapter MUST call `ReportUsage`
after every model response (including the last) with that turn's tokens.
When the plan's budget is a currency amount (`Plan.Budget()` resource
`"cents"`), every report MUST carry `CostCents`, priced at the bird's
rates; otherwise `ReportUsage` returns an error. When the budget is
spent and the plan recalls on exhaustion, it returns
`RecallBudgetExhausted`. The adapter then stops the agent and ends the
session with that reason, and any further `Stoop` is thwarted. Guard
sessions accept reports and never recall.

### 3.5 EndSession

Ends the session exactly once: it writes the `cast_summary` quill entry,
closes the log, and returns a `SessionSummary` (counts, reason,
duration, quill path, total usage). A second call is an error. The
adapter MUST call it however the session ended, passing the reason:
the `RecallReason` a stoop or `ReportUsage` returned, a reason from §5,
or `""`, which records `agent_complete` for a cast and `session_ended`
for a guard session.

### 3.6 Executor

```go
type Executor interface {
	Execute(intent string, params map[string]any) ExecResult
}
```

An executor runs an intent the session has already authorized. It MUST
NOT make its own policy decisions. `NewResolverExecutor(plan, specsDir)`
is the LKI resolver: it runs the intent's implementation as a real
command in the plan's workspace, inside the execution sandbox
(`LKI_SANDBOX=auto|require|off`). `NewStubExecutor()` returns canned
results, for tests and dry runs. A framework MAY supply its own
executor.

### 3.7 Plan and session accessors

`Plan.Bird()`, `Plan.Quarry()`, `Plan.Falconer()`, `Plan.Budget()` and
`Plan.IsGuard()` expose what an adapter needs from the plan.
`Session.CastID()`, `Session.QuillPath()`, `Session.IsGuard()` and
`Session.InterruptReason()` describe a live session.

## 4. Adapter responsibilities

A conforming adapter:

1. MUST translate `ToolManifest` into the framework's tool format (§3.2).
2. MUST route every LKI-backed tool call through `Stoop` and return the
   outcome to the agent: the result, the execution error, the reject
   reason, or the thwart reason.
3. In cast mode, MUST give the agent the plan's quarry as its task.
4. MUST call `ReportUsage` after every model response (§3.4).
5. MUST stop the agent when a stoop returns `Recalled` or `ReportUsage`
   returns a reason, and MUST NOT call `Stoop` again for that session.
6. MUST call `EndSession` once, with the reason the session ended (§5).
7. SHOULD end the session with `Session.InterruptReason()` when its
   process is interrupted (SIGINT, SIGTERM, or the framework's own
   cancellation), so the log is finalized.
8. MUST serialize calls on a session (§3).

## 5. How sessions end

| Reason | Set by |
|---|---|
| `agent_complete` | The adapter: the agent finished (cast) |
| `thwarted_stoop` | `Stoop`: a thwart matched an abort rule in the plan |
| `stoop_limit` | `Stoop`: the plan's stoop limit was reached |
| `timeout` | `Stoop`: the plan's duration elapsed |
| `budget_exhausted` | `ReportUsage`: the budget was spent |
| `explicit` | `Stoop`, after `gauntlet recall --cast <id>` wrote a recall request next to the quill log (honored before the next stoop); or the adapter, via `InterruptReason`, when its process is interrupted |
| `interrupted` | The adapter, via `InterruptReason`, when the process is interrupted on a plan with `abort_on.explicit: false` (which also ignores `gauntlet recall`) |
| `model_refusal` | The adapter: the model declined to continue |
| `agent_error` | The adapter: the agent failed, for example on a model API error |
| `session_ended` | `EndSession` default for a guard session |

## 6. Audit

Every counted stoop (§3.3 step 2 onward) writes exactly one quill entry,
including rejections and thwarts. `EndSession` writes the summary entry.
Cast entries carry `cast_id`. Guard entries leave it empty and are
identified by `principal.session_id` and the label `mode:guard`. A
framework running a guard session indefinitely segments its log by
ending the session and starting a new one.

## 7. Out of process: MCP

`gauntlet mcp --plan <plan>` serves one session over the Model Context
Protocol (stdio, newline-delimited JSON-RPC 2.0), so any MCP client
integrates with no adapter code.

| MCP | Surface A |
|---|---|
| `initialize` | The session already exists; the server reports its mode |
| `tools/list` | `ToolManifest` (`name`, `description`, `inputSchema`) |
| `tools/call` | `Stoop`. `Allowed` returns the result as text. `Thwarted`, `Rejected` and execution failures return a tool error (`isError: true`) naming the reason (and the policies, for a thwart). |
| Connection close | `EndSession` with the session's default reason; an interrupt ends it with `InterruptReason` |

One connection is one session. MCP carries no model usage, so a cast's
token or cost budget isn't enforced over MCP; guard plans are the
intended input. When a cast is recalled, the recalling call's result
says so, the session ends, and every later `tools/call` fails with the
recall reason. There is no out-of-band recall notification.

## 8. Integration tiers (informative)

| Tier | How | Sees |
|---|---|---|
| 1. Native components | Framework-native components built on its extension points (for Agenkit: `LKIAgent` and `CedarMiddleware`, in the agenkit repository) calling Surface A | Every interception point the framework's pipeline exposes |
| 2. Interceptor adapter | The framework's tools replaced by tools that call `Stoop`, in process | Tool calls |
| 3. Protocol | `gauntlet mcp` | Tool calls, out of process |

All tiers conform to the same contract. The tier decides how much of the
agent's behavior flows through `Stoop`, not whether the contract holds.

## 9. Conformance

[`cmd/lki-agent`](../../cmd/lki-agent/) is the reference consumer: a
deliberately minimal LLM agent that exercises every operation and
responsibility above. [`examples/adapter`](../../examples/adapter/) is a
separate Go module that builds against the exported API alone, which
shows that an out-of-module framework can integrate.

## 10. Not in this version

- A bespoke out-of-process protocol (Surface B; MCP covers out-of-process
  use today).
- Deployment topology (same host, sidecar, remote): the contract assumes
  none.
- Recording sandbox status and session-level context in the quill
  (F-048).

## 11. Versioning

This document is immutable. Breaking or additive changes to the contract
ship as `contract/v0.2/`, with the Go API change in the lki release that
implements it. The rationale and history behind this version are in the
design draft's last revision, linked from
[design/agent-integration-contract-draft.md](../../design/agent-integration-contract-draft.md).

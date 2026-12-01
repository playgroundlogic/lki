# Design: Agent Integration Contract (draft)

**Status:** Design draft; defines how agent frameworks integrate with LKI
**Tracks:** [F-050 (#11)](https://github.com/playgroundlogic/lki/issues/11)
**Date:** 2026-05-20

## Status of this document

A draft. It defines the contract by which any agent framework —
Agenkit, CrewAI, LangChain, a bespoke agent loop — integrates with
the LKI substrate. Surface A (the in-process Go API in `gauntlet/`) is
implemented; the rest of this document is the design the remaining
work targets.

It pairs with F-039 (LKI as policy-engine-agnostic). Where F-039
decouples LKI from the policy engine *below* it, this document
decouples LKI from the agent framework *above* it.

## The principle

LKI is substrate. Substrate does not couple to any one consumer.

The temptation, when building the demo, is to wire LKI directly to
Agenkit — import the framework, build against its agent model, ship.
That works for one demo and forecloses every other integration. The
moment LKI depends on Agenkit's specific types, CrewAI and LangChain
users can't adopt LKI without first adopting Agenkit.

The correct architecture: LKI defines a contract. Agent frameworks
write thin adapters to that contract. LKI depends on no framework;
each framework's adapter depends on LKI. The dependency arrow points
*toward* LKI, never away from it.

This is the same shape as F-039's policy-engine decoupling:

| | Below LKI | Above LKI |
|---|---|---|
| Coupling risk | One policy engine (Cedar) | One agent framework (Agenkit) |
| Decoupled by | F-039 — projection targets | F-050 — integration contract |
| LKI's role | Defines projection rules; Cedar is canonical example | Defines integration contract; frameworks adapt |
| Dependency direction | Projection tooling depends on the engine, not LKI on it | Framework adapter depends on LKI, not LKI on it |

Together: **LKI is the substrate in the middle.** It defines how
policy engines receive its specs (projection) and how agent
frameworks invoke its intents (integration contract). It depends on
neither.

## What LKI is, architecturally

Strip away the falconry vocabulary and the format-spec detail, and
LKI is one thing: **a policy-enforcing, audit-emitting, execution-
managing layer that sits between an agent and its tools.**

```
   Agent framework                LKI substrate              Real effects
   (Agenkit / CrewAI /     +-----------------------+
    LangChain / bespoke)   |  policy enforcement   |
        |                  |  (PDP evaluation)     |
        |  "call tool X"   |                       |
        +----------------->|  audit emission       |---> filesystem,
        |                  |  (quill per stoop)    |     network,
        |<-----------------|                       |     git, etc.
        |  result/thwart   |  execution            |
                           |  (resolver pipeline)  |
                           +-----------------------+
```

The agent framework believes it is calling tools. It is calling LKI.
LKI evaluates policy, executes the intent if permitted, records a
quill, and returns the result (or a thwart). This is the
**interceptor** position — LKI intercepts tool calls.

Everything else — the cast lifecycle, the flight plan, the falconry
vocabulary — is layered on top of this core interceptor role.

## Two integration models

There are two ways an agent framework and LKI can be wired together.

### Model 1: LKI drives (host-drives)

LKI runs the loop. It calls the agent for its next action, evaluates,
executes, and calls the agent again with the result. The agent is a
passive responder.

This is what Session 3's gauntlet `Agent` interface assumes:
`Brief / NextAction / Observe`. The gauntlet drives; the agent
responds.

**Problem:** real agent frameworks don't want to be driven. Agenkit's
`Agent.Process()`, CrewAI's crew execution, LangChain's agent
executor — each runs its *own* loop. Forcing them into a passive
`NextAction` responder means fighting the framework's design. Some
frameworks don't even expose a clean "give me one step" function.

Model 1 works for simple agents and for testing (Session 3's
`ScriptedAgent` is a Model 1 agent). It does not generalize to
arbitrary frameworks.

### Model 2: framework drives, LKI intercepts (interceptor)

The framework runs its own loop. Whenever it wants to invoke a tool,
that call is routed through LKI. LKI evaluates, executes, audits,
returns. LKI never drives the loop; it sits in the path of tool
calls.

**Why this generalizes:** every agent framework already has a
tool-call mechanism. Agenkit has `Tool`. CrewAI has tools. LangChain
has tools. The integration is always the same shape: the framework's
tools are replaced by (or wrapped with) LKI-backed tools. The
framework runs exactly as it normally would; it simply happens that
its tools now enforce policy and emit audit records.

Model 2 is the contract this document defines. Model 1 survives as
an internal/testing convenience, not as the published integration
path.

## Two modes of use

The interceptor role supports two distinct modes, and recognizing
both clarifies the contract.

### Cast mode

Bounded execution under a flight plan. The full falconry model: a
cast has a quarry, a scope, a budget, recall conditions. The gauntlet
manages the cast lifecycle — stoop counting, timeout, recall
triggers. When a limit is hit, the cast ends.

This is what the demo exercises. It's the right mode for "run this
agent on this bounded task with these guardrails."

### Guard mode

No bounded cast. The agent runs indefinitely; every tool call is
policy-checked and recorded, but there is no quarry, no budget, no
recall. LKI is simply an always-on policy-and-audit layer.

Guard mode matters because it directly serves the audit/debugging
audience. Someone running a coding agent for days doesn't want a
bounded cast — they want every action the agent took to be
policy-checked and logged, so that "what did the agent do, and
when, and was any of it denied?" has a precise answer. Guard mode is
LKI as a permanent policy/audit proxy.

The contract serves both. Guard mode is the interceptor core. Cast
mode is guard mode plus lifecycle management. A framework integrating
with LKI in guard mode gets policy + audit; the same framework in
cast mode additionally gets bounded execution.

## The contract: two surfaces

The integration contract has two surfaces — what LKI exposes, and
what the framework's adapter must provide.

### Surface A — the gauntlet API (what LKI exposes)

```
StartSession(config) -> Session
    config carries either a cast plan (cast mode) or a guard plan
    (guard mode: a flight plan's scope and falconer compiled with
    flightplan-compile --guard). Returns a session handle.

ToolManifest(session) -> []ToolDefinition
    The LKI intents available in this session, as tool definitions.
    The framework's adapter translates these into its native tool
    format. (This is what tools-from-lki produces.)

Stoop(session, intentName, params) -> StoopOutcome
    Submit a tool invocation. LKI evaluates policy, executes if
    permitted, emits a quill, and returns:
      - decision: Allowed | Thwarted
      - result:   the intent result (when Allowed)
      - thwart:   the reason + determining policy (when Thwarted)
      - sessionStatus: Running | Recalled(reason)
    In guard mode sessionStatus is always Running. In cast mode it
    becomes Recalled when a lifecycle limit is hit, or when the
    falconer has run `gauntlet recall` (reason Explicit; the stoop
    is thwarted, not executed).

ReportUsage(session, usage) -> RecallReason
    Report one model turn's token usage (and its cost, when the
    budget is a currency amount). LKI sees stoops, not model calls,
    so the agent reports usage after every response. Returns
    BudgetExhausted when the cast budget is spent and the plan
    recalls on exhaustion; later Stoops are thwarted.

EndSession(session) -> SessionSummary
    Explicit termination. Returns the cast/session summary and
    finalizes the quill log. When the framework's process is
    interrupted, it ends the session with session.InterruptReason():
    Explicit, or Interrupted when the plan sets abort_on.explicit:
    false.
```

That is the entire contract surface LKI exposes. Five operations
(ReportUsage was added for budget enforcement, #42).
Everything an agent framework needs to integrate.

### Surface B — adapter responsibilities (what the framework provides)

A framework's LKI adapter must:

1. **Translate the tool manifest.** Take `ToolManifest`'s
   `ToolDefinition`s and express them in the framework's native tool
   format. (Agenkit `Tool`, CrewAI tool, LangChain `Tool`, etc.)

2. **Route tool invocations through `Stoop`.** When the framework's
   agent invokes one of the LKI-backed tools, the adapter calls
   `Stoop` and returns the result (or surfaces the thwart) to the
   agent in whatever way the framework expects.

3. **Honor the recall signal.** When `Stoop` returns
   `sessionStatus: Recalled`, the adapter stops the agent. How it
   stops depends on the framework — cancel a context, raise a
   stop condition, return a terminal message. Cast mode requires
   this; guard mode never recalls.

4. **Pass the quarry as the task.** In cast mode, the cast plan's
   quarry is the agent's task/goal. The adapter feeds it to the
   framework as the agent's prompt/objective.

That is the entire adapter responsibility. A competent adapter for
any framework is a small amount of code — it's a translation layer,
not a reimplementation.

## Integration levels: in-process and out-of-process

The contract is defined abstractly above. It is realized at two
levels.

### In-process (Go interface)

For Go-based frameworks (Agenkit), the contract is a Go interface.
The framework's adapter imports the LKI module and calls the gauntlet
API directly. No serialization, no network. This is the tightest,
fastest integration.

Agenkit integrates here.

### Out-of-process (protocol)

For non-Go frameworks (CrewAI and LangChain are Python), the contract
is realized as a protocol. The LKI gauntlet runs as a process; the
framework talks to it over the wire. The four gauntlet API operations
become protocol messages.

The Go interface is the source of truth; the protocol is a faithful
projection of it. This mirrors F-039's pattern — one canonical form,
other realizations derived from it.

## MCP as the out-of-process protocol

The natural protocol for the out-of-process case is **MCP (Model
Context Protocol).** MCP already standardizes exposing tools to AI
agents. An MCP server exposes tools; an MCP client (the agent
framework) consumes them.

**LKI's gauntlet can be an MCP server.** LKI intents are exposed as
MCP tools. Any MCP-capable agent framework — and the list is growing
fast — gets LKI policy enforcement and audit *without a custom
adapter at all*. The framework just points its MCP client at the LKI
gauntlet. Tool calls flow through MCP to the gauntlet, which does
PDP + execution + quill, and returns results or thwarts as MCP tool
responses.

This is the strongest version of the framework-agnostic story: not
"every framework needs an adapter" but "every MCP-capable framework
works with zero adapter, because MCP *is* the adapter."

**The gap:** MCP has no native concept of a bounded cast — no
recall, no budget, no stoop limit. MCP tool exposure is "here are
tools, use them." This is exactly where the cast-mode / guard-mode
distinction earns its place:

- **Guard mode maps onto MCP cleanly and completely.** Policy + audit
  on every tool call, no lifecycle. LKI-as-MCP-server in guard mode
  is a complete, natural fit. This is likely the highest-volume use
  of LKI — always-on policy/audit for any MCP agent.

- **Cast mode maps onto MCP with a documented degradation.** The cast
  plan is loaded server-side. Recall surfaces as tool calls beginning
  to return errors (`"cast recalled: budget exhausted"`) once a limit
  is hit. It's not as clean as a native recall signal, but "tool
  calls start erroring with a recall reason" is a workable behavior,
  and the quill log still records the complete bounded cast.

So: LKI-as-MCP-server is the zero-adapter integration path. Guard
mode is its sweet spot. Cast mode works with a known degradation.
Frameworks wanting first-class cast semantics use the in-process Go
interface or a richer protocol; everyone else uses MCP and gets the
substrate's core value immediately.

## Integration depth: three tiers

The interceptor contract (Surface A) is what every integration calls
into. What varies between integrations is **how much of the
framework's behavior gets routed through it**. This produces three
tiers, shallow to deep. They are not competing options; they are a
spectrum, and a given framework can be reached at any tier.

### Tier 3 — protocol (MCP): zero-adapter reach

LKI's gauntlet exposed as an MCP server. Any MCP-capable consumer
uses LKI with no custom code. Widest reach, lowest fidelity.

What it routes through LKI: tool calls only. What it misses: every
agent behavior that isn't a tool call — planning, memory writes,
sub-agent spawning, reflection loops, retries, routing decisions.
Out-of-process, so quills capture tool parameters but not the
agent's surrounding reasoning context. And it couples the
integration to a protocol — MCP today, Skills now, some successor
tomorrow — that is itself still moving. Betting LKI's enforcement
story on whichever capability-delivery mechanism is current repeats
F-050's coupling mistake at the protocol layer.

Implemented as `gauntlet mcp --plan <plan>` (stdio; `initialize`,
`ping`, `tools/list`, `tools/call`), with no MCP SDK dependency.

Tier 3 is the reach play: "works with anything MCP speaks" is
genuinely valuable. But it is the lowest-common-denominator, and
relying on it alone leaves real holes — the agent's non-tool-call
behavior is neither enforced nor audited.

### Tier 2 — interceptor adapter: in-process, tool-boundary

A thin per-framework adapter implementing Surface B. The framework's
tools are replaced with LKI-backed tools that route through `Stoop`.
In-process (no serialization boundary) when the framework's language
matches LKI's. Still intercepts only at the tool boundary — the same
"only sees tool calls" limitation as Tier 3, but with in-process
fidelity and no protocol dependency.

Tier 2 is the right tier for a framework worth supporting without
deep investment.

### Tier 1 — native components: deep, full-fidelity

LKI integrated as first-class components built on the framework's
own extension points. For Agenkit this is **LKIAgent + CedarMiddleware**:

- **CedarMiddleware** slots into Agenkit's middleware pipeline
  (alongside batching, caching, retry, circuit-breaker, rate
  limiting, etc.). Middleware is Agenkit's native mechanism for
  cross-cutting concerns; a policy-enforcement middleware is the
  idiomatic way to add LKI enforcement. Because it is pipeline
  middleware, it enforces at every interception point the pipeline
  exposes — not only at the tool-call boundary. Agent behaviors that
  never become a tool call are still visible to it. This is the
  hole that Tiers 2 and 3 leave and Tier 1 closes.

- **LKIAgent** is an Agenkit `Agent` implementation that is natively
  LKI-aware — it understands casts, quills, and flight plans
  directly rather than having them bolted on. For an Agenkit user
  who wants LKI, `LKIAgent` is the drop-in agent type.

Tier 1 routes the framework's full behavior through LKI, in-process,
with no protocol dependency. The quill can capture reasoning context
because the enforcement lives inside the agent loop. This is the
recommended tier for any framework with real investment — and
Agenkit, the reference framework and the dogfooding target, gets the
Tier 1 treatment.

All three tiers conform to the same Surface A contract —
CedarMiddleware calls `Stoop` just as the MCP server does. The tier
determines how much of the framework flows through that call, not
whether the contract is honored. CedarMiddleware is not superseded
by the interceptor contract; it is the richest *conformance* to it.

### Where framework adapters live

Framework adapters — LKIAgent + CedarMiddleware for Agenkit, and the
equivalents for any other framework — import the framework. They are
framework-dependent code. Per the substrate principle, **LKI does
not host them.** They live in the framework's own repository:
LKIAgent + CedarMiddleware in the agenkit repo, a LangChain adapter
in the LangChain ecosystem, a CrewAI adapter in CrewAI's, and so on.

The dependency arrow points one way: the framework's adapter depends
on LKI; LKI depends on no framework. This keeps the core lki module
framework-free and — just as important — keeps every framework on
equal footing. LKI ships no "blessed" integration that quietly
privileges one framework over another. LKI ships the *contract*;
frameworks adapt to it, in their own repos, on their own terms, or
not at all.

Concretely, the Agenkit Tier 1 components are built in the agenkit
repository as an Agenkit work item, targeting this contract
document. They are not part of the lki repo and not an LKI work
session.

### Per-framework summary

- **Agenkit** — Tier 1. LKIAgent + CedarMiddleware. The reference
  deep integration and the dogfooding target.
- **CrewAI, LangChain** — Tier 3 today (via MCP, zero-adapter), with
  Tier 1 native components a legitimate future investment if those
  ecosystems warrant it. Each would get its own native equivalent
  built on that framework's extension points (a middleware or
  callback-handler analogue plus an LKI-aware agent type).
- **Bespoke Go agent** — Tier 2 (call Surface A directly), or Tier 1
  if the bespoke agent is worth the depth.
- **Anything MCP-capable** — Tier 3 for free.

## What this means for the current gauntlet

Session 3 built the gauntlet with a `Brief / NextAction / Observe`
`Agent` interface — a Model 1 (host-drives) design. That work is not
wasted, but its role is now clear:

- **Model 1 / the `Agent` interface stays internal.** It remains the
  clean seam for `ScriptedAgent` (deterministic testing) and for
  simple host-driven agents. It is not the published integration
  contract.

- **The published contract is Surface A** (the gauntlet API:
  `StartSession / ToolManifest / Stoop / ReportUsage / EndSession`). This is the
  interceptor-model API that frameworks adapt to.

- **The gauntlet core is shared.** Cast lifecycle, PDP enforcement,
  quill emission, recall logic, intent execution — Session 3 built
  these. Both the Model 1 internal interface and the Surface A
  published contract wrap the same core. The core doesn't change;
  it gains a second way to be invoked.

In other words: Session 3 built the engine and one way to drive it
(host-drives, for tests). This contract adds the second, primary way
to drive it (interceptor, for real frameworks). The engine is
unchanged.

## The reference agent

If framework adapters live in the frameworks' own repositories, then
LKI itself ships no framework integration at all. That raises a
question the substrate principle forces us to answer: how does LKI
demonstrate and exercise its own contract?

The answer is a **reference agent** — a deliberately minimal,
LLM-driven agent shipped in the lki repo. It is not optional; it is
the necessary consequence of the adapters-live-in-frameworks
decision. LKI must be able to exercise its own contract without
reaching for a framework, and the reference agent is how.

What it is:

- **The executable specification of the contract.** Prose contracts
  have gaps; a working consumer does not. An implementer building
  the Agenkit Tier 1 components reads the reference agent to see
  exactly what conforming to Surface A looks like.
- **The demo driver.** It makes the LKI demo runnable end-to-end on
  LKI's own dependency footprint — no framework pulled in.
- **A real agent, not a scripted one.** It calls a real LLM (the
  Anthropic SDK directly) and genuinely decides its actions. It is
  minimal in *architecture*, not fake. This is what distinguishes it
  from Session 3's `ScriptedAgent`.
- **Permanently minimal, on purpose.** No middleware pipeline, no
  memory hierarchy, no sub-agents, no retry or circuit-breaking. If
  it grew those it would stop being a good reference. Its value is
  being the *smallest* thing that is both a real agent and a
  contract-conforming consumer. It is not a competitor to Agenkit or
  LangChain and must never become one.

A minimal reference agent still exercises Surface A *completely*.
Surface A is fundamentally a tool-call mediation contract (`Stoop`);
an agent that makes tool calls exercises all of it. The richer
integration tiers route more of a framework's *internal* behavior
through the same Surface A — they do not enlarge it. Minimal does not
mean under-exercised.

The reference agent depends on the Anthropic SDK — an LLM client, not
a framework — plus LKI's own packages. It is a `cmd/` program, not
part of the core lki library. (Working name `cmd/lki-agent`; a
falconry name such as "eyas" — a nestling hawk taken for training —
is available if wanted.)

## Sequencing

Remaining work is tracked as sub-issues of [F-050 (#11)](https://github.com/playgroundlogic/lki/issues/11), in milestone
[lki 0.2.0 — Integration surface](https://github.com/playgroundlogic/lki/milestone/2):
guard mode ([#56](https://github.com/playgroundlogic/lki/issues/56)), the MCP server ([#57](https://github.com/playgroundlogic/lki/issues/57)), the out-of-process
protocol ([#58](https://github.com/playgroundlogic/lki/issues/58)) and graduating this contract ([#59](https://github.com/playgroundlogic/lki/issues/59)). Making
Surface A usable from other modules is [#55](https://github.com/playgroundlogic/lki/issues/55). Validation against
CrewAI and LangChain is [#89](https://github.com/playgroundlogic/lki/issues/89). The Agenkit Tier 1 integration
(LKIAgent + CedarMiddleware) is built in the agenkit repository and
targets this contract, using the reference agent as its conformance
exemplar.

## Relationship to F-039 and the substrate thesis

F-039 and F-050 together state what LKI is:

> LKI is the substrate between agent frameworks and the effects
> their agents have on the world. It defines how its specs project
> to policy engines (F-039: Cedar is the canonical projection, not
> a requirement) and how agent frameworks invoke its intents (F-050:
> a small interceptor contract, MCP as the zero-adapter path). It
> depends on neither the engine below nor the framework above.

This is the same architectural posture as the most durable
infrastructure layers — LSP between editors and language servers,
OCI between image builders and container runtimes, MCP itself
between AI apps and tool providers. Each defines a contract and
depends on neither side. LKI takes that posture for the
agent-policy-audit layer.

## Open questions

**Q1.** Is the Go interface the normative contract with the protocol
derived from it, or should the protocol (likely MCP-based) be
co-normative? Tentative: Go interface is normative; protocol is a
projection. Revisit if a protocol-first framework forces the issue.

**Q2.** In cast mode over MCP, the recall degradation is "tool calls
start erroring." Is that sufficient, or does cast-mode-over-MCP need
an out-of-band recall channel (e.g. an MCP notification)? Tentative:
start with the degradation; add a channel only if real use demands it.
`gauntlet mcp` ([#57](https://github.com/playgroundlogic/lki/issues/57)) implements the degradation: the call that
triggers a recall returns its result plus a `[RECALLED]` line, the
session ends, and every later `tools/call` is a tool error naming
the reason. MCP also carries no model usage, so a cast's budget isn't
enforced over it; guard mode is the intended fit.

**Q3.** Where does the gauntlet process run relative to an
out-of-process agent — same host, sidecar, remote service? Each has
different trust and latency properties. Likely all three are valid
deployments; the contract shouldn't assume one.

**Q4 (resolved, [#56](https://github.com/playgroundlogic/lki/issues/56)).** Guard mode has no flight plan, so where does its
policy set come from? A guard plan: a flight plan's `scope` and
`falconer` (optionally `bird`), with no quarry, budget or recall,
compiled by `flightplan-compile --guard` through the same scope-to-Cedar
path as a cast, safety floor included. A bare Cedar policy set was
rejected because it would skip that compilation. A guard session's
quill entries leave `cast_id` empty and are identified by
`principal.session_id` and the label `mode:guard`; a framework running
one indefinitely segments its log by ending the session and starting a
new one.

**Q5 (resolved).** Framework adapters (LKIAgent, CedarMiddleware,
and any future equivalents) live in the framework's own repository,
not in the lki repo. LKI hosts no framework integration. See "Where
framework adapters live" above. The consequence — that LKI needs its
own reference agent to demonstrate and exercise the contract — is
addressed in "The reference agent."

## What this draft is

A design draft for the contract by which agent frameworks integrate
with LKI. It is the agent-framework-facing sibling of F-039's
policy-engine-facing decoupling. It stays in `design/` until the
contract has been exercised by an external integration, then graduates
to a formal location — a chapter in a future format version or its own
versioned contract document ([#59](https://github.com/playgroundlogic/lki/issues/59)).

## Cross-references

- [F-050 (#11)](https://github.com/playgroundlogic/lki/issues/11) — the finding this elaborates; [F-039 (#26)](https://github.com/playgroundlogic/lki/issues/26) — the policy-engine sibling
- [FLIGHT_PLAN_FORMAT.md](../format/flight-plan/v0.1/FLIGHT_PLAN_FORMAT.md) — cast mode consumes flight plans / cast plans
- [../CLAUDE.md](../CLAUDE.md) — companion-projects section needs updating per Q5

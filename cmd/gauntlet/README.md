# gauntlet

The LKI cast execution runtime.

## What this tool does

`gauntlet` executes agent casts under Cedar policy enforcement.
It consumes a compiled cast plan (from `flightplan-compile`), drives
an agent through the cast, enforces Cedar policy on every tool call
(stoop), emits audit log entries (quills), and terminates per recall
conditions.

```
gauntlet cast --plan <castplan.yaml>   # Execute a cast
gauntlet quills --cast <cast-id>       # Show quills for a cast
gauntlet recall --cast <cast-id>       # Recall a running cast
gauntlet mcp --plan <plan.yaml>        # Serve a session over MCP (stdio)
```

## Agent and executor

`gauntlet cast` is a test harness. It replays a fixed tool-call sequence
from `--script` (a JSON list of `{"tool_name", "input"}` steps, or
`{"done": true}`), so a cast is reproducible in CI and in fixtures, and it
calls no model. The resolver executes each intent that Cedar allows, as
in a real cast. With no `--script`, the agent finishes at once.

For an LLM-driven cast, use [`lki-agent`](../lki-agent/), which runs the
model loop through Surface A. The gauntlet CLI won't grow an LLM driver of
its own; one model loop is enough to maintain.

## Cast plan

The gauntlet consumes a cast plan produced by `flightplan-compile`:

```
flightplan-compile --output cast.yaml myplan.yaml
gauntlet cast --plan cast.yaml
```

## Output during cast

Each stoop produces one line on stdout:

```
cast/8f2a3b4c started  quarry: Migrate JSON config files...
cast/8f2a3b4c stoop/01 Filesystem::Read /home/scott/src/configs-demo/...   ALLOW   3ms
cast/8f2a3b4c stoop/02 Filesystem::Write /home/scott/src/configs-demo/...  ALLOW   4ms
cast/8f2a3b4c stoop/07 Network::Outbound api.openai.com:443/https   THWART   policy: no-network-permitted
cast/8f2a3b4c recall  thwarted_stoop
```

## Recall

A falconer recalls a running cast in one of two ways. Interrupting the
`gauntlet cast` or `lki-agent` process (Ctrl-C, SIGINT or SIGTERM) ends
the cast at the next point it can stop and writes the `cast_summary`
quill; a second interrupt exits at once. From another terminal,
`gauntlet recall --cast <id>` writes `<cast-id>.recall` next to the
cast's quill log (pass the same `--quill-dir`), and the cast stops
before its next stoop. Either way the summary records recall reason
`explicit`.

A plan with `abort_on.explicit: false` ignores `gauntlet recall`. An
interrupt still ends it, because the process is stopping, but the
summary records `interrupted`, not `explicit`.

## MCP server

`gauntlet mcp --plan <plan.yaml>` serves one session's intents as MCP
tools over stdio, so any MCP client gets LKI policy and audit with no
adapter. `tools/list` returns the session's tool manifest; each
`tools/call` goes through `Stoop`. An allowed call returns the intent
result. A thwarted or rejected call returns a tool error (`isError`)
whose text gives the reason and the determining policies. One
connection is one session; closing stdin ends it and writes the
summary quill.

A guard plan (`flightplan-compile --guard`) is the usual input. A cast
plan also works: once the cast is recalled, every later call fails with
the recall reason. MCP carries no model usage, so a cast's token or cost
budget isn't enforced over MCP. stdout carries only the protocol; status
lines go to stderr. Register it with a client as a stdio server, for
example:

```json
{"command": "gauntlet", "args": ["mcp", "--plan", "/path/to/guard.yaml",
  "--specs-dir", "/path/to/lki/specs/cli", "--quill-dir", "/path/to/quills"]}
```

## Execution sandbox

Cedar authorizes each stoop before it runs. The resolver then runs the
command inside an OS sandbox derived from the same intent spec and
workspace, as a second fence (F-051):

| | Allowed |
|---|---|
| Writes | The stoop's private temp directory (`TMPDIR`, deleted afterwards), plus the workspace when the intent declares a filesystem write or delete or a state mutation |
| Network | Only when the intent declares a network capability (`fetch_url`) |
| Reads | Everything except `$HOME`, where only the workspace, the tool binary, `~/.gitconfig` and `~/.config/git` are readable |

On macOS the sandbox is `sandbox-exec`. On Linux it is Landlock
(kernel 5.13+; network fencing needs Landlock ABI 4, kernel 6.7+): the
resolver re-executes its own binary as a small helper that applies the
ruleset and then runs the command. `LKI_SANDBOX` selects the mode:
`auto` (default) sandboxes where the platform allows and otherwise
runs unsandboxed, `require` fails a stoop that can't be sandboxed, and
`off` disables it.

Limits: UDP (and so DNS) isn't fenced on Linux; there are no CPU or
memory limits; reads outside `$HOME` are governed by Cedar alone; git
features that read other files under `$HOME` (a global excludes file,
GPG commit signing) fail under the sandbox. Run with `LKI_SANDBOX=off`
if a cast needs them.

## Quill log

Each cast produces a JSONL quill log at `.lki/quills/<cast-id>.jsonl`.
Full audit entries per LKI_FORMAT Chapter 10 schema.

## Exit codes

| Code | Meaning |
|------|---------|
| 0    | Cast completed (any recall reason) |
| 1    | Error (cast plan invalid, specs not found, etc.) |
| 2    | Usage error |
| 130  | The cast ended because the process was interrupted |

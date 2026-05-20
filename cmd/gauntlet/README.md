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
```

## Session 3 status

This session implements the gauntlet with a **scripted agent** (predetermined
tool call sequences) and **stubbed intent execution** (canned results). No
real Anthropic API calls; no real command execution.

Session 4 wires in:
- `AnthropicAgent` implementing the same `agent.Agent` interface
- The real resolver pipeline replacing `intentstub.StubExecutor`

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

## Quill log

Each cast produces a JSONL quill log at `.lki/quills/<cast-id>.jsonl`.
Full audit entries per LKI_FORMAT Chapter 10 schema.

## Exit codes

| Code | Meaning |
|------|---------|
| 0    | Cast completed (any recall reason) |
| 1    | Error (cast plan invalid, specs not found, etc.) |
| 2    | Usage error |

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
```

## Agent and executor

The CLI reads a predetermined tool-call sequence from `--script`.
The resolver executes each intent that Cedar allows. For an LLM-driven
cast, use [`lki-agent`](../lki-agent/).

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

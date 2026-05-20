# tools-from-lki

Emit Anthropic-compatible tool definitions from LKI specs or a cast plan.

## What this tool does

LKI specs contain rich signal — parameter types, constraints, examples, and
anti-patterns — that improves model first-time-right invocation rates when
included in tool definitions. tools-from-lki extracts that signal and emits
Anthropic SDK-compatible tool definitions.

Two modes:

**`--specs-dir`**: Load all v0.2 specs from a directory; emit tool definitions
for all of them. Useful for debugging, documentation, and building complete
tool sets.

**`--cast-plan`**: Load a compiled cast plan; emit tool definitions only for
the `allowed_intents` in the plan. This is the gauntlet's primary use case.

## Usage

```
tools-from-lki [flags]

Flags:
  --specs-dir=<path>     Load all specs from this directory
  --cast-plan=<path>     Load cast plan and emit only allowed intents
  --specs-base=<path>    Specs directory for resolving cast plan intents (default: ./specs/cli)
  --pretty               Indent JSON output
  --count                Print count of tool definitions to stderr
```

Exactly one of `--specs-dir` or `--cast-plan` is required.

## Output

JSON array of tool definitions:

```json
[
  {
    "name": "fetch_url",
    "description": "Retrieve content from a URL via HTTP/HTTPS...",
    "input_schema": {
      "type": "object",
      "properties": {
        "url": {"type": "string", "format": "uri", ...},
        "timeout": {"type": "string", "pattern": "...", ...}
      },
      "required": ["url"]
    }
  },
  ...
]
```

## Exit codes

| Code | Meaning |
|------|---------|
| 0    | Success |
| 1    | Error (parse failure, no specs found, etc.) |
| 2    | Usage error (bad flags) |

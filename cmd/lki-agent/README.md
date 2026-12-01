# lki-agent

The LKI reference agent — a minimal, LLM-driven agent that consumes Surface A.

## What this is

lki-agent is:
- **The executable specification** of the LKI integration contract. An
  implementer building an Agenkit/CrewAI/LangChain adapter reads this to
  see exactly what conforming to Surface A looks like.
- **The demo driver** for LKI casts. It makes the demo runnable end-to-end
  on LKI's own dependency footprint — no framework pulled in.
- **Permanently minimal**. No middleware, no memory hierarchy, no sub-agents,
  no retry or circuit-breaking. If it grew those, it would stop being a good
  reference. Its value is being the *smallest* thing that is both a real agent
  and a contract-conforming consumer.

lki-agent does NOT replace Agenkit, CrewAI, or LangChain. It is a reference
implementation; those frameworks write thin adapters to the same Surface A
contract that lki-agent demonstrates.

## Usage

```
lki-agent --plan <castplan.yaml>

Flags:
  --plan <path>      Compiled cast plan (from flightplan-compile) [required]
  --model <name>     Override the cast plan's bird (default: the plan's bird; a warning is printed when they differ)
  --provider <name>  anthropic (first-party Claude API, default) or bedrock (Amazon Bedrock)
  --aws-region <r>   AWS region for --provider bedrock (default: AWS_REGION)
  --aws-profile <p>  AWS profile for --provider bedrock (default: the AWS credential chain)
  --bedrock-endpoint runtime|mantle
                     runtime (default): bedrock-runtime, models called through an inference
                     profile (claude-sonnet-5-5 → us.anthropic.claude-sonnet-5-5);
                     mantle: Claude in Amazon Bedrock (anthropic.claude-sonnet-5-5), which
                     must be enabled for the AWS account
  --bedrock-inference-profile us|eu|apac|jp|au|global
                     Inference profile scope for the runtime endpoint (default: from the region)
  --input-usd-per-mtok, --output-usd-per-mtok <n>
                     Price override for currency budgets (default: built-in first-party list
                     price for the bird; required with --provider bedrock)
  --specs-dir <path> LKI specs directory (default: ./specs/cli)
  --quill-dir <path> Quill log directory (default: .lki/quills)
  --verbose          Print stoop summary lines (default: true)

Environment:
  ANTHROPIC_API_KEY  Credential for --provider anthropic
  AWS_REGION, AWS_PROFILE (or other AWS credentials)
                     Credentials for --provider bedrock
```

## Quick demo

```bash
# 1. Compile a flight plan
flightplan-compile --output /tmp/demo.cast.yaml cmd/flightplan-compile/testdata/example1_json_to_yaml.yaml

# 2. Run the agent (first-party API)
ANTHROPIC_API_KEY=sk-ant-... lki-agent --plan /tmp/demo.cast.yaml

# …or through Amazon Bedrock, with Bedrock's per-MTok prices for the bird
lki-agent --plan /tmp/demo.cast.yaml --provider bedrock \
  --input-usd-per-mtok <in> --output-usd-per-mtok <out>
```

## What happens

1. Loads the cast plan and starts a gauntlet session (Surface A: `StartSession`)
2. Gets the tool manifest (`ToolManifest`) and translates to Anthropic tool format
3. Sends the quarry + tools to Claude
4. For each tool call Claude makes: calls `Stoop`, returns the result (or thwart)
5. When Claude says it's done or the session is recalled: `EndSession`
6. Prints summary; quill log at `.lki/quills/<cast-id>.jsonl`

Ctrl-C (or SIGTERM) ends the cast with `EndSession(session.InterruptReason())`.
That is recall reason `explicit`, or `interrupted` when the plan sets
`abort_on.explicit: false`. A summary quill is written and the exit
status is 130. `gauntlet recall --cast <id>` from another terminal
recalls the cast before its next stoop.

## Execution

The resolver executes authorized intents in the cast workspace.
The agent receives tool results and execution errors, and quills record
policy decisions and execution outcomes. Each command runs inside the
execution sandbox described in the [gauntlet README](../gauntlet/README.md#execution-sandbox).

## The LLM seam

The `LLM` interface in `llm.go` is why lki-agent is testable without API keys:

```go
type LLM interface {
    Complete(ctx, LLMRequest) (LLMResponse, error)
}
```

- `AnthropicLLM` calls the real API (used in production)
- `FakeLLM` returns scripted responses (used in tests)

The same seam that makes lki-agent testable shows framework adapter authors
how to build their own: the LLM is a pluggable detail, not a hard dependency.

## Surface A conformance

lki-agent exercises all four Surface A operations:

| Operation | Where |
|---|---|
| `StartSession` | `RunCast`, line ~50 |
| `ToolManifest` | `RunCast`, translated to Anthropic tools |
| `Stoop` | Per tool_use block in the LLM loop |
| `EndSession` | After the loop exits |

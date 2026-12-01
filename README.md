# LKI

LLM Knowledge Intent — a format for declaring agent-invokable operations under Cedar policy enforcement.

## What this is

LKI is the policy and verification layer beneath agent tool calls. It provides a structured intent format that LLMs can consume directly, projection rules to Cedar for capability enforcement, an audit log substrate for after-the-fact verification, and an optional Tool-SI training path for high-volume specialized intents.

## How LKI relates to agent runtimes

LKI sits between an agent framework and a policy engine and depends on neither. A framework calls the five Surface A operations in [`gauntlet`](gauntlet/) (`StartSession`, `ToolManifest`, `Stoop`, `ReportUsage`, `EndSession`) and gets policy enforcement, budget enforcement and an audit entry for every tool call. Framework adapters live in the framework's own repository; [lki-agent](cmd/lki-agent/) is the minimal reference consumer. Below LKI, intent specs project to Cedar, which the gauntlet evaluates in process.

Platform-native runtimes overlap with this. Amazon Bedrock AgentCore Gateway mediates an agent's tool calls over MCP, and AgentCore Policy evaluates Cedar policies on each call before the tool runs. If your agents run on AgentCore and their tools sit behind a Gateway, that is enforcement at the same boundary the gauntlet occupies.

What LKI adds is the layer such policies are written against. An AgentCore policy names a tool and tests its raw input (`context.input.amount < 500`). An LKI spec declares what an invocation does: the paths it reads or writes, the hosts it reaches, the state it changes. The projection turns that into Cedar over capabilities, such as `Filesystem::Write` on a canonicalized path inside the workspace, so one policy covers every intent that writes files. The specs aren't tied to a platform; the same set drives a cast on a laptop, in CI or on any cloud. The audit entry (a *quill*) is a per-call, content-addressed record of the decision and the policies that made it, built for audit rather than operational telemetry.

The two compose. LKI's output is already Cedar, so generating AgentCore Gateway and policy configuration from LKI specs is a projection target, as Anthropic tool definitions are today. It isn't built.

## Where to start

- **Format specification:** [format/v0.2/LKI_FORMAT.md](format/v0.2/LKI_FORMAT.md)
- **Migration from v0.1:** [migrations/v0.1-to-v0.2.md](migrations/v0.1-to-v0.2.md)
- **Open findings (toward v0.3):** [issues labeled `type:finding`](https://github.com/playgroundlogic/lki/issues?q=is%3Aopen+label%3Atype%3Afinding)
- **Flight plan format:** [format/flight-plan/v0.1/FLIGHT_PLAN_FORMAT.md](format/flight-plan/v0.1/FLIGHT_PLAN_FORMAT.md)
- **Project status:** [board](https://github.com/orgs/playgroundlogic/projects/4) and [milestones](https://github.com/playgroundlogic/lki/milestones)

## Reference specifications

v0.2 ships seven specs covering common CLI operations:

| Intent | Version | Spec |
|---|---|---|
| fetch_url | 2.0.0 | [specs/cli/fetch_url/v2.0.0.yaml](specs/cli/fetch_url/v2.0.0.yaml) |
| read_file | 2.0.0 | [specs/cli/read_file/v2.0.0.yaml](specs/cli/read_file/v2.0.0.yaml) |
| grep_files | 2.0.0 | [specs/cli/grep_files/v2.0.0.yaml](specs/cli/grep_files/v2.0.0.yaml) |
| list_directory | 2.0.0 | [specs/cli/list_directory/v2.0.0.yaml](specs/cli/list_directory/v2.0.0.yaml) |
| remove_files | 2.0.0 | [specs/cli/remove_files/v2.0.0.yaml](specs/cli/remove_files/v2.0.0.yaml) |
| commit_changes | 2.0.0 | [specs/cli/commit_changes/v2.0.0.yaml](specs/cli/commit_changes/v2.0.0.yaml) |
| write_file | 2.0.0 | [specs/cli/write_file/v2.0.0.yaml](specs/cli/write_file/v2.0.0.yaml) |

Each intent has a frozen v1.0.0 form (v0.1 format) alongside its v2.0.0 form (v0.2 format) for historical reference and pinning.

## Cedar projections

All seven v2.0.0 intents have generated Cedar projections under [projections/](projections/), demonstrating the three-tier policy structure (safety floor, baseline, tenant template).

## Tools and demo

The tools under [cmd/](cmd/) validate specs, generate Cedar policies and model tool
definitions, compile flight plans, and run casts. The [gauntlet CLI](cmd/gauntlet/)
runs scripted casts and reads quills, and the [reference agent](cmd/lki-agent/)
runs LLM-driven casts. Both execute authorized intents through the resolver.
The [migration command](cmd/lki-migrate/) is a stub.

The [JSON-to-YAML demo](demo/) shows a cast from policy compilation through
filesystem changes, a Git commit, and audit verification.

## License

Apache 2.0. See [LICENSE](LICENSE).

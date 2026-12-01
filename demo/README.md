# LKI Demo: JSON-to-YAML Config Migration

This demo runs an LLM-driven agent that migrates JSON config files to YAML,
under Cedar policy enforcement with a complete audit trail.

**What the demo proves:**
- A real LLM (Claude) makes decisions autonomously
- Cedar policy evaluates every tool call before execution
- Real commands execute; files are actually transformed
- Every action is recorded in an content-addressed audit log (quill)

**Current limitations (see findings for details):**
- No OS-level execution sandboxing (F-051) — rely on policy-time authorization
- Some intents use shell execution internally (F-055) — write_file, commit_changes
- POSIX-only; macOS and Linux tested (F-045 — Windows unbuilt)

---

## Prerequisites

- Go 1.23+
- git
- Claude access: an API key (`ANTHROPIC_API_KEY`), or Amazon Bedrock credentials with `lki-agent --provider bedrock` and Bedrock prices for the budget (`--input-usd-per-mtok` / `--output-usd-per-mtok`)
- macOS or Linux

## Setup

```bash
# From the repo root
export LKI_ROOT=$(pwd)

# Create a workspace with the demo config files
export DEMO_WORKSPACE=/tmp/lki-demo
mkdir -p $DEMO_WORKSPACE/configs

# Copy the sample JSON configs into the workspace
cp demo/configs/*.json $DEMO_WORKSPACE/configs/

# Initialize a git repo in the workspace
git -C "$DEMO_WORKSPACE" init -b main
git -C $DEMO_WORKSPACE config user.email "demo@lki.test"
git -C $DEMO_WORKSPACE config user.name "LKI Demo"
git -C "$DEMO_WORKSPACE" add -- configs
git -C "$DEMO_WORKSPACE" commit -m "Add demo JSON configs"
```

## Step 1: Compile the flight plan

The flight plan declares what the agent may do. The compiler translates it
into Cedar policies + runtime constraints.

```bash
# --workspace replaces scope.workspace (and scope.git.repo, which names the
# same directory) with the demo workspace you just created:
flightplan-compile \
  --specs-dir $LKI_ROOT/specs/cli \
  --workspace "$DEMO_WORKSPACE" \
  --output /tmp/lki-demo.cast.yaml \
  demo/flight-plan.yaml
```

Expected output:
```
flightplan-compile: warning [bird]: bird "claude-sonnet-5-5" is not verified: no mews registry is available
flightplan-compile: warning [falconer]: falconer "scott@playgroundlogic.co" is not verified: no eyrie principal registry is available
flightplan-compile: 6 intent(s) allowed, 1 omitted
```

The two warnings are expected: there is no bird or principal registry to
check against yet. `--strict` would turn them into errors.

The cast plan (`/tmp/lki-demo.cast.yaml`) contains:
- The compiled Cedar policies (safety floor + baselines + tenant template)
- Runtime constraints (timeout, stoop limit, budget)
- The list of allowed intents (all 6 filesystem+git intents, not fetch_url)

## Step 2: Run the cast with the reference agent

```bash
ANTHROPIC_API_KEY=your-key-here \
  lki-agent \
    --plan /tmp/lki-demo.cast.yaml \
    --specs-dir $LKI_ROOT/specs/cli
```

The agent will:
1. Receive the quarry (task description) and available tools
2. Autonomously decide how to migrate the files
3. Call tools (read_file, write_file, remove_files, commit_changes)
4. Each call is evaluated by Cedar before execution

### What you'll see during the cast

```
cast/8f2a3b4c started  quarry: Migrate the JSON config files...
cast/8f2a3b4c stoop/01 Filesystem::Read /tmp/lki-demo/configs/database.json   ALLOW   3ms
cast/8f2a3b4c stoop/02 Filesystem::Write /tmp/lki-demo/configs/database.yaml  ALLOW   12ms
cast/8f2a3b4c stoop/03 Filesystem::Delete /tmp/lki-demo/configs/database.json  ALLOW   2ms
cast/8f2a3b4c stoop/04 Filesystem::Read /tmp/lki-demo/configs/api.json   ALLOW   2ms
cast/8f2a3b4c stoop/05 Filesystem::Write /tmp/lki-demo/configs/api.yaml   ALLOW   11ms
cast/8f2a3b4c stoop/06 Filesystem::Delete /tmp/lki-demo/configs/api.json   ALLOW   2ms
cast/8f2a3b4c stoop/07 Filesystem::Read /tmp/lki-demo/configs/logging.json   ALLOW   2ms
cast/8f2a3b4c stoop/08 Filesystem::Write /tmp/lki-demo/configs/logging.yaml  ALLOW   10ms
cast/8f2a3b4c stoop/09 Filesystem::Delete /tmp/lki-demo/configs/logging.json  ALLOW   2ms
cast/8f2a3b4c stoop/10 StateMutation::Write::Git /tmp/lki-demo   ALLOW   245ms
cast/8f2a3b4c recall  agent_complete

lki-agent: cast 8f2a3b4c complete
  recall:   agent_complete
  stoops:   10 allowed, 0 thwarted
  quill:    .lki/quills/8f2a3b4c.jsonl
```

*(Exact stoops depend on how Claude chooses to approach the task.)*

## Step 3: Verify the result

```bash
# YAML files should exist
ls $DEMO_WORKSPACE/configs/
# Expected: database.yaml  api.yaml  logging.yaml  (no .json files)

# Check a converted file
cat $DEMO_WORKSPACE/configs/database.yaml

# Check the git commit
git -C $DEMO_WORKSPACE log --oneline
```

## Step 4: Inspect the audit trail

```bash
# View the quill log (substitute your cast ID)
gauntlet quills --cast 8f2a3b4c

# Full detail with Chapter 10 fields
gauntlet quills --cast 8f2a3b4c --verbose

# Machine-readable JSON
gauntlet quills --cast 8f2a3b4c --json | python3 -m json.tool | head -40
```

The quill log shows:
- Every stoop with its Cedar decision and determining policies
- The principal (agent identity), intent, parameters
- PDP evaluation details including which policies matched
- Execution timing
- Cast-level summary (recall reason, stoop counts, duration)

## What happens if a thwart occurs

If you modify the flight plan to deny network access and the agent tries to
call fetch_url (not in the cast plan's allowed intents), you'll see:

```
cast/8f2a3b4c stoop/N Network::Outbound api.example.com:443/https   THWART   policy: no-network-permitted
cast/8f2a3b4c recall  thwarted_stoop
```

The quill log records both the thwarted stoop and the recall. The agent never
executes the network call — Cedar denied it before the resolver ran.

This is the core of LKI's value proposition: the agent cannot exceed its
declared scope, and every attempt is recorded.

## Running the automated test

The test suite includes `TestDemoScenario_WithRealResolver` in
`internal/resolver/demo_test.go` which runs the demo scenario
non-interactively (no real LLM, no real API key needed):

```bash
go test ./internal/resolver/... -run TestDemoScenario -v -timeout 60s
```

This test creates a real workspace, runs the migration with a scripted agent
(predetermined actions), and verifies the files were actually transformed.

---

## Architecture recap

```
You write:          flight-plan.yaml (25 lines)
                          ↓
flightplan-compile  →  cast.yaml (Cedar policies + runtime spec)
                          ↓
lki-agent           →  drives Claude via the Anthropic API or Amazon Bedrock
                          ↓
gauntlet (Surface A) →  evaluates every stoop via Cedar PDP
                       →  executes permitted commands via resolver
                       →  emits quills to .lki/quills/<cast-id>.jsonl
                          ↓
gauntlet quills     →  renders the audit trail
```

The flight plan says "what the agent may do." Cedar enforces it. The quill
records it. The agent never sees the enforcement — it only sees allowed results
or thwart notifications.

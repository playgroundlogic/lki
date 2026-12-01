// Package main is the reference agent for the LKI integration contract.
//
// lki-agent is a deliberately minimal, LLM-driven agent that consumes
// Surface A (github.com/playgroundlogic/lki/gauntlet). It is:
//   - The executable specification of the integration contract
//   - The demo driver for the JSON-to-YAML (and other) casts
//   - A real agent (calls a real LLM), not a scripted one
//   - Permanently minimal: no middleware, no memory, no sub-agents
//
// The CLI uses the LKI resolver to execute authorized intents.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/playgroundlogic/lki/gauntlet"
	"github.com/playgroundlogic/lki/internal/version"
)

func main() {
	showVersion := flag.Bool("version", false, "Print tool and LKI format versions")
	planPath := flag.String("plan", "", "Path to compiled cast plan YAML (required)")
	model := flag.String("model", "", "Override the cast plan's bird (LLM model identifier)")
	specsDir := flag.String("specs-dir", "", "LKI specs directory (default: ./specs/cli)")
	quillDir := flag.String("quill-dir", ".lki/quills", "Quill log directory")
	verbose := flag.Bool("verbose", true, "Print stoop summary lines to stdout")
	inPrice := flag.Float64("input-usd-per-mtok", 0, "Input price override in USD per million tokens (with --output-usd-per-mtok)")
	outPrice := flag.Float64("output-usd-per-mtok", 0, "Output price override in USD per million tokens (with --input-usd-per-mtok)")
	provider := flag.String("provider", "anthropic", "Where to reach Claude: anthropic (first-party API) or bedrock (Amazon Bedrock)")
	awsRegion := flag.String("aws-region", "", "AWS region for --provider bedrock (default: AWS_REGION)")
	awsProfile := flag.String("aws-profile", "", "AWS profile for --provider bedrock (default: the AWS credential chain)")
	bedrockEndpoint := flag.String("bedrock-endpoint", "runtime", "Bedrock endpoint: runtime (bedrock-runtime, inference-profile IDs) or mantle (Claude in Amazon Bedrock, anthropic.-prefixed IDs)")
	inferenceProfile := flag.String("bedrock-inference-profile", "", "Inference profile scope for --bedrock-endpoint runtime: us, eu, apac, jp, au or global (default: from the AWS region)")

	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: lki-agent [flags]\n\n")
		fmt.Fprintf(os.Stderr, "Run an LKI cast with a real LLM agent.\n")
		fmt.Fprintf(os.Stderr, "--provider anthropic needs an Anthropic credential (ANTHROPIC_API_KEY);\n")
		fmt.Fprintf(os.Stderr, "--provider bedrock uses AWS credentials and needs explicit prices for currency budgets.\n\n")
		fmt.Fprintf(os.Stderr, "Flags:\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	if *showVersion {
		version.Print("lki-agent")
		return
	}

	if *planPath == "" {
		fmt.Fprintln(os.Stderr, "lki-agent: --plan is required")
		flag.Usage()
		os.Exit(2)
	}

	plan, err := gauntlet.LoadPlan(*planPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "lki-agent: %v\n", err)
		os.Exit(1)
	}

	if *model != "" && *model != plan.Bird() {
		fmt.Fprintf(os.Stderr, "lki-agent: warning: --model %s overrides the plan's bird %q; the quill records both\n", *model, plan.Bird())
	}

	var llm LLM
	switch *provider {
	case "anthropic":
		llm = NewAnthropicLLM()
	case "bedrock":
		var b *AnthropicLLM
		var err error
		switch *bedrockEndpoint {
		case "runtime":
			b, err = NewBedrockRuntimeLLM(context.Background(), *awsRegion, *awsProfile, *inferenceProfile)
		case "mantle":
			b, err = NewBedrockMantleLLM(context.Background(), *awsRegion, *awsProfile)
		default:
			err = fmt.Errorf("unknown --bedrock-endpoint %q (want runtime or mantle)", *bedrockEndpoint)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "lki-agent: %v\n", err)
			os.Exit(1)
		}
		llm = b
	default:
		fmt.Fprintf(os.Stderr, "lki-agent: unknown --provider %q (want anthropic or bedrock)\n", *provider)
		os.Exit(2)
	}

	ctx := interruptContext()

	summary, err := RunCast(ctx, plan, llm, RunConfig{
		Model:    *model,
		SpecsDir: *specsDir,
		QuillDir: *quillDir,
		Verbose:  *verbose,
		Executor: gauntlet.NewResolverExecutor(plan, *specsDir),
		Price:    Price{InputPerMTok: *inPrice, OutputPerMTok: *outPrice},
		// Bedrock prices differ from the first-party list in pricing.go.
		RequireExplicitPrice: *provider == "bedrock",
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "lki-agent: %v\n", err)
		if summary.CastID != "" {
			fmt.Fprintf(os.Stderr, "  recall:   %s\n", summary.RecallReason)
			fmt.Fprintf(os.Stderr, "  stoops:   %d allowed, %d thwarted\n", summary.AllowedStoops, summary.ThwartedStoops)
			fmt.Fprintf(os.Stderr, "  usage:    %d input, %d output tokens, %.2f¢\n", summary.Usage.InputTokens, summary.Usage.OutputTokens, summary.Usage.CostCents)
			fmt.Fprintf(os.Stderr, "  quill:    %s\n", summary.QuillPath)
		}
		os.Exit(1)
	}

	fmt.Fprintf(os.Stderr, "\nlki-agent: cast %s complete\n", summary.CastID)
	fmt.Fprintf(os.Stderr, "  recall:   %s\n", summary.RecallReason)
	fmt.Fprintf(os.Stderr, "  stoops:   %d allowed, %d thwarted\n", summary.AllowedStoops, summary.ThwartedStoops)
	fmt.Fprintf(os.Stderr, "  usage:    %d input, %d output tokens, %.2f¢\n", summary.Usage.InputTokens, summary.Usage.OutputTokens, summary.Usage.CostCents)
	fmt.Fprintf(os.Stderr, "  quill:    %s\n", summary.QuillPath)
	if ctx.Err() != nil {
		os.Exit(130)
	}
}

// interruptContext returns a context cancelled by the first SIGINT or
// SIGTERM, so the cast ends with a summary quill; a second signal kills
// the process as usual.
func interruptContext() context.Context {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	go func() {
		<-ctx.Done()
		stop()
		fmt.Fprintln(os.Stderr, "\nlki-agent: interrupted; ending the cast (interrupt again to exit now)")
	}()
	return ctx
}

// castKickoff is the user turn that opens every cast.
const castKickoff = "Carry out the task in the system prompt using the tools provided. Stop when it is done."

// RunConfig configures a RunCast call.
type RunConfig struct {
	CastID   string // injectable for tests; empty → random
	Model    string // LLM model; empty → the cast plan's bird
	SpecsDir string
	QuillDir string
	Verbose  bool
	Executor gauntlet.Executor
	// Price overrides the list price used to cost each model turn.
	Price Price
	// RequireExplicitPrice disables the built-in first-party list prices,
	// for providers whose prices differ (Amazon Bedrock).
	RequireExplicitPrice bool
}

// RunCast is the testable core: starts a gauntlet session, runs the LLM loop,
// ends the session. Accepts an LLM interface so tests can inject FakeLLM.
func RunCast(ctx context.Context, plan *gauntlet.Plan, llm LLM, cfg RunConfig) (gauntlet.SessionSummary, error) {
	if plan.IsGuard() {
		return gauntlet.SessionSummary{}, fmt.Errorf("RunCast: this is a guard plan, which has no quarry; lki-agent runs casts")
	}
	if cfg.Model == "" {
		cfg.Model = plan.Bird()
	}
	if cfg.Model == "" {
		return gauntlet.SessionSummary{}, fmt.Errorf("RunCast: cast plan has no bird; set one in the flight plan or pass --model")
	}

	// Price model turns when the budget is a currency amount; fail before
	// spending anything if the model can't be priced.
	var price Price
	if limit, resource := plan.Budget(); resource == "cents" && limit > 0 {
		if cfg.RequireExplicitPrice && (cfg.Price.InputPerMTok <= 0 || cfg.Price.OutputPerMTok <= 0) {
			return gauntlet.SessionSummary{}, fmt.Errorf("RunCast: the budget is a currency amount and this provider's prices differ from the first-party list; pass --input-usd-per-mtok and --output-usd-per-mtok")
		}
		p, err := priceFor(cfg.Model, cfg.Price)
		if err != nil {
			return gauntlet.SessionSummary{}, fmt.Errorf("RunCast: %w", err)
		}
		price = p
	}

	// Start the gauntlet session (Surface A)
	s, err := gauntlet.StartSession(gauntlet.SessionConfig{
		Plan:     plan,
		SpecsDir: cfg.SpecsDir,
		QuillDir: cfg.QuillDir,
		CastID:   cfg.CastID,
		Verbose:  cfg.Verbose,
		Model:    cfg.Model,
		Executor: cfg.Executor,
	})
	if err != nil {
		return gauntlet.SessionSummary{}, fmt.Errorf("RunCast: StartSession: %w", err)
	}
	// fail ends the session with agent_error, so the quill still gets its
	// cast summary, and returns that summary with the error.
	fail := func(err error) (gauntlet.SessionSummary, error) {
		sum, _ := gauntlet.EndSession(s, gauntlet.RecallAgentError)
		return sum, err
	}

	// Get tool manifest and translate to LLM tool format
	manifest := gauntlet.ToolManifest(s)
	llmTools := make([]LLMTool, len(manifest))
	for i, td := range manifest {
		llmTools[i] = LLMTool{
			Name:        td.Name,
			Description: td.Description,
			InputSchema: td.InputSchema,
		}
	}

	// Run the LLM conversation loop
	// The quarry is the system prompt. The Messages API needs the
	// conversation to open with a user turn, so the cast opens with one.
	messages := []LLMMessage{{Role: "user", Content: []LLMContent{{Type: "text", Text: castKickoff}}}}
	var recallReason gauntlet.RecallReason

	for {
		// An interrupt ends the cast between turns.
		if ctx.Err() != nil {
			recallReason = s.InterruptReason()
			break
		}

		// Send to LLM
		resp, err := llm.Complete(ctx, LLMRequest{
			System:    plan.Quarry(),
			Messages:  messages,
			Tools:     llmTools,
			Model:     cfg.Model,
			MaxTokens: defaultMaxTokens,
		})
		if err != nil {
			if ctx.Err() != nil {
				// Interrupted mid-request: the model turn never completed.
				recallReason = s.InterruptReason()
				break
			}
			return fail(fmt.Errorf("RunCast: LLM: %w", err))
		}

		// Report this turn's usage against the cast budget.
		budgetRecall, err := gauntlet.ReportUsage(s, gauntlet.Usage{
			InputTokens:              resp.Usage.InputTokens,
			OutputTokens:             resp.Usage.OutputTokens,
			CacheCreationInputTokens: resp.Usage.CacheCreationInputTokens,
			CacheReadInputTokens:     resp.Usage.CacheReadInputTokens,
			CostCents:                price.CostCents(resp.Usage),
		})
		if err != nil {
			return fail(fmt.Errorf("RunCast: %w", err))
		}
		if budgetRecall != "" {
			recallReason = budgetRecall
			break
		}
		if resp.StopReason == "refusal" {
			fmt.Fprintf(os.Stderr, "lki-agent: the model declined to continue (category %q); ending the cast\n", resp.RefusalCategory)
			recallReason = gauntlet.RecallModelRefusal
			break
		}

		// Collect assistant's content blocks
		assistantBlocks := resp.Blocks
		messages = append(messages, LLMMessage{Role: "assistant", Content: assistantBlocks, Raw: resp.Raw})

		// Check for tool calls in the response
		var toolResults []LLMContent
		recalled := false

		for _, block := range assistantBlocks {
			if block.Type != "tool_use" {
				continue
			}
			if ctx.Err() != nil {
				recallReason = s.InterruptReason()
				recalled = true
				break
			}

			// Submit stoop through Surface A
			outcome, err := gauntlet.Stoop(s, block.ToolName, block.ToolInput)
			if err != nil {
				return fail(fmt.Errorf("RunCast: Stoop(%s): %w", block.ToolName, err))
			}

			// Convert outcome to tool_result for the LLM
			resultContent, isError := toolResultContent(outcome)
			toolResults = append(toolResults, LLMContent{
				Type:              "tool_result",
				ToolResultID:      block.ToolUseID,
				ToolResultContent: resultContent,
				IsError:           isError,
			})

			if outcome.SessionStatus == gauntlet.Recalled {
				recallReason = outcome.RecallReason
				recalled = true
				break
			}
		}

		// Append tool results as user message
		if len(toolResults) > 0 {
			messages = append(messages, LLMMessage{Role: "user", Content: toolResults})
		}

		// Stop conditions
		if recalled {
			break
		}
		if resp.StopReason == "end_turn" || len(toolResults) == 0 {
			// Agent said it's done (no tool calls) or stop_reason is end_turn
			break
		}
	}

	if recallReason == "" {
		recallReason = gauntlet.RecallAgentComplete
	}

	return gauntlet.EndSession(s, recallReason)
}

// toolResultContent renders a stoop outcome as tool_result content, and
// reports whether it is a failed tool call. An allowed intent that failed
// to execute is an error: the model must not read it as an empty result.
func toolResultContent(outcome gauntlet.StoopOutcome) (string, bool) {
	switch {
	case outcome.Decision == gauntlet.Rejected:
		return fmt.Sprintf("[REJECTED] %s", outcome.RejectReason), true
	case outcome.Decision != gauntlet.Allowed:
		return fmt.Sprintf("[THWARTED] %s", outcome.ThwartReason), false
	case outcome.ExecutionError != "":
		return fmt.Sprintf("[EXECUTION FAILED] %s", outcome.ExecutionError), true
	}
	return formatResult(outcome.Result), false
}

// formatResult converts an intent result to a string for the LLM tool_result.
func formatResult(result any) string {
	if result == nil {
		return "done"
	}
	switch v := result.(type) {
	case string:
		return v
	case map[string]any:
		// JSON-ish summary
		var parts []string
		for k, val := range v {
			parts = append(parts, fmt.Sprintf("%s: %v", k, val))
		}
		return fmt.Sprintf("{%s}", joinStrings(parts, ", "))
	default:
		return fmt.Sprintf("%v", v)
	}
}

func joinStrings(ss []string, sep string) string {
	result := ""
	for i, s := range ss {
		if i > 0 {
			result += sep
		}
		result += s
	}
	return result
}

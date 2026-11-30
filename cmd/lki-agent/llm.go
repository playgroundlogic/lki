package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/bedrock"
	"github.com/anthropics/anthropic-sdk-go/option"
	"github.com/aws/aws-sdk-go-v2/config"
)

// LLM is the minimal interface between the agent loop and an LLM backend.
type LLM interface {
	Complete(ctx context.Context, req LLMRequest) (LLMResponse, error)
}

type LLMRequest struct {
	System    string
	Messages  []LLMMessage
	Tools     []LLMTool
	Model     string
	MaxTokens int64
}

type LLMMessage struct {
	Role    string
	Content []LLMContent
	// Raw is the provider's own form of an assistant turn (LLMResponse.Raw).
	// When set, it is sent back verbatim instead of being rebuilt from
	// Content, so thinking blocks and every other block survive unchanged.
	Raw any
}

type LLMContent struct {
	Type              string
	Text              string
	ToolUseID         string
	ToolName          string
	ToolInput         map[string]any
	ToolResultID      string
	ToolResultContent string
	// IsError marks a tool_result as a failed tool call.
	IsError bool
}

type LLMTool struct {
	Name        string
	Description string
	InputSchema map[string]any
}

type LLMResponse struct {
	StopReason string
	Blocks     []LLMContent
	Usage      LLMUsage
	// RefusalCategory is set when StopReason is "refusal".
	RefusalCategory string
	// Raw is the provider's own form of the assistant turn, for replay.
	Raw any
}

// LLMUsage is the token usage of one model response.
type LLMUsage struct {
	InputTokens              int64
	OutputTokens             int64
	CacheCreationInputTokens int64
	CacheReadInputTokens     int64
}

// defaultMaxTokens leaves room for adaptive thinking as well as the reply;
// thinking counts toward max_tokens on current models.
const defaultMaxTokens = 16000

// AnthropicLLM calls Claude through the Messages API, either first-party or
// through Amazon Bedrock.
type AnthropicLLM struct {
	messages *anthropic.MessageService
	// modelID maps a Claude model ID to the provider's ID.
	modelID func(string) string
}

// NewAnthropicLLM uses the first-party Claude API (ANTHROPIC_API_KEY or
// another credential the SDK resolves).
func NewAnthropicLLM() *AnthropicLLM {
	c := anthropic.NewClient()
	return &AnthropicLLM{messages: &c.Messages, modelID: func(m string) string { return m }}
}

// NewBedrockRuntimeLLM uses Claude on Amazon Bedrock's bedrock-runtime
// endpoint (InvokeModel with the Messages request body), signed with the
// AWS credential chain. Current Claude models are invoked there through an
// inference profile, so model IDs become "<scope>.anthropic.<model>".
// inferenceProfile is the scope (us, eu, apac, jp, au or global); empty
// derives it from the region (us-* → us, eu-* → eu). Empty region and
// awsProfile fall back to AWS_REGION and the default credential chain.
func NewBedrockRuntimeLLM(ctx context.Context, region, awsProfile, inferenceProfile string) (*AnthropicLLM, error) {
	if region == "" {
		region = os.Getenv("AWS_REGION")
	}
	scope, err := bedrockScope(inferenceProfile, region)
	if err != nil {
		return nil, err
	}
	var opts []func(*config.LoadOptions) error
	if region != "" {
		opts = append(opts, config.WithRegion(region))
	}
	if awsProfile != "" {
		opts = append(opts, config.WithSharedConfigProfile(awsProfile))
	}
	cfg, err := config.LoadDefaultConfig(ctx, opts...)
	if err != nil {
		return nil, fmt.Errorf("AWS config: %w", err)
	}
	c := anthropic.NewClient(bedrock.WithConfig(cfg))
	return &AnthropicLLM{messages: &c.Messages, modelID: func(m string) string { return BedrockInferenceProfileID(m, scope) }}, nil
}

// bedrockScope resolves the inference-profile scope: an explicit value, or
// the geography of the AWS region.
func bedrockScope(explicit, region string) (string, error) {
	switch explicit {
	case "us", "eu", "apac", "jp", "au", "global":
		return explicit, nil
	case "":
	default:
		return "", fmt.Errorf("unknown --bedrock-inference-profile %q (want us, eu, apac, jp, au or global)", explicit)
	}
	switch {
	case strings.HasPrefix(region, "us-"):
		return "us", nil
	case strings.HasPrefix(region, "eu-"):
		return "eu", nil
	}
	return "", fmt.Errorf("can't derive a Bedrock inference profile from region %q; pass --bedrock-inference-profile", region)
}

// BedrockInferenceProfileID maps a Claude model ID to its bedrock-runtime
// inference profile ID ("us.anthropic.claude-sonnet-5-5"). IDs already in a
// Bedrock form pass through unchanged.
func BedrockInferenceProfileID(model, scope string) string {
	if strings.HasPrefix(model, "anthropic.") || strings.Contains(model, ".anthropic.") || strings.HasPrefix(model, "arn:") {
		return model
	}
	return scope + ".anthropic." + model
}

// NewBedrockMantleLLM uses Claude in Amazon Bedrock, the Messages API on the
// bedrock-mantle endpoint, through the SDK's Mantle client. The account must
// have Claude in Amazon Bedrock enabled; model IDs are "anthropic.<model>".
// Empty region and profile fall back to AWS_REGION and the default AWS
// credential chain.
func NewBedrockMantleLLM(ctx context.Context, region, profile string) (*AnthropicLLM, error) {
	return newBedrockLLM(ctx, bedrock.MantleClientConfig{AWSRegion: region, AWSProfile: profile})
}

func newBedrockLLM(ctx context.Context, cfg bedrock.MantleClientConfig, opts ...option.RequestOption) (*AnthropicLLM, error) {
	c, err := bedrock.NewMantleClient(ctx, cfg, opts...)
	if err != nil {
		return nil, fmt.Errorf("Bedrock client: %w", err)
	}
	return &AnthropicLLM{messages: &c.Messages, modelID: BedrockModelID}, nil
}

// BedrockModelID maps a Claude model ID to its Claude in Amazon Bedrock
// (Mantle) form by adding the "anthropic." prefix. IDs already in a Bedrock form (prefixed, a
// cross-region inference profile such as "us.anthropic...", or an ARN)
// pass through unchanged.
func BedrockModelID(model string) string {
	if strings.HasPrefix(model, "anthropic.") || strings.Contains(model, ".anthropic.") || strings.HasPrefix(model, "arn:") {
		return model
	}
	return "anthropic." + model
}

func (a *AnthropicLLM) Complete(ctx context.Context, req LLMRequest) (LLMResponse, error) {
	if req.Model == "" {
		return LLMResponse{}, fmt.Errorf("no model given")
	}
	model := a.modelID(req.Model)
	maxTokens := req.MaxTokens
	if maxTokens == 0 {
		maxTokens = defaultMaxTokens
	}

	var msgs []anthropic.MessageParam
	for _, m := range req.Messages {
		if raw, ok := m.Raw.(anthropic.MessageParam); ok && m.Role == "assistant" {
			// Replay the assistant turn exactly as returned.
			msgs = append(msgs, raw)
			continue
		}
		var blocks []anthropic.ContentBlockParamUnion
		for _, c := range m.Content {
			switch c.Type {
			case "text":
				blocks = append(blocks, anthropic.NewTextBlock(c.Text))
			case "tool_use":
				blocks = append(blocks, anthropic.NewToolUseBlock(c.ToolUseID, c.ToolInput, c.ToolName))
			case "tool_result":
				blocks = append(blocks, anthropic.NewToolResultBlock(c.ToolResultID, c.ToolResultContent, c.IsError))
			}
		}
		switch m.Role {
		case "user":
			msgs = append(msgs, anthropic.NewUserMessage(blocks...))
		case "assistant":
			msgs = append(msgs, anthropic.NewAssistantMessage(blocks...))
		}
	}

	var tools []anthropic.ToolUnionParam
	for _, t := range req.Tools {
		tp := anthropic.ToolParam{
			Name:        t.Name,
			InputSchema: toolInputSchema(t.InputSchema),
		}
		if t.Description != "" {
			tp.Description = anthropic.String(t.Description)
		}
		tools = append(tools, anthropic.ToolUnionParam{OfTool: &tp})
	}

	params := anthropic.MessageNewParams{
		Model:     anthropic.Model(model),
		MaxTokens: maxTokens,
		Messages:  msgs,
	}
	if req.System != "" {
		params.System = []anthropic.TextBlockParam{{Text: req.System}}
	}
	if len(tools) > 0 {
		params.Tools = tools
	}

	resp, err := a.messages.New(ctx, params)
	if err != nil {
		return LLMResponse{}, fmt.Errorf("Claude API: %w", err)
	}

	usage := LLMUsage{
		InputTokens:              resp.Usage.InputTokens,
		OutputTokens:             resp.Usage.OutputTokens,
		CacheCreationInputTokens: resp.Usage.CacheCreationInputTokens,
		CacheReadInputTokens:     resp.Usage.CacheReadInputTokens,
	}
	// A refusal is a normal response; check it before reading content.
	if resp.StopReason == anthropic.StopReasonRefusal {
		return LLMResponse{
			StopReason:      "refusal",
			RefusalCategory: string(resp.StopDetails.Category),
			Usage:           usage,
		}, nil
	}

	var blocks []LLMContent
	for _, block := range resp.Content {
		if tb := block.AsText(); tb.Type == "text" {
			blocks = append(blocks, LLMContent{Type: "text", Text: tb.Text})
		} else if tub := block.AsToolUse(); tub.Type == "tool_use" {
			var input map[string]any
			json.Unmarshal(tub.Input, &input)
			blocks = append(blocks, LLMContent{
				Type:      "tool_use",
				ToolUseID: tub.ID,
				ToolName:  tub.Name,
				ToolInput: input,
			})
		}
	}

	return LLMResponse{
		StopReason: string(resp.StopReason),
		Blocks:     blocks,
		Usage:      usage,
		Raw:        resp.ToParam(),
	}, nil
}

type FakeLLM struct {
	script []LLMResponse
	pos    int
	// Models records the model named in each request, for tests.
	Models []string
}

func NewFakeLLM(script []LLMResponse) *FakeLLM {
	return &FakeLLM{script: script}
}

func (f *FakeLLM) Complete(_ context.Context, req LLMRequest) (LLMResponse, error) {
	f.Models = append(f.Models, req.Model)
	if f.pos >= len(f.script) {
		return LLMResponse{
			StopReason: "end_turn",
			Blocks:     []LLMContent{{Type: "text", Text: "Task complete."}},
		}, nil
	}
	resp := f.script[f.pos]
	f.pos++
	return resp, nil
}

// toolInputSchema converts a manifest JSON Schema object ({"type":
// "object", "properties": ..., "required": ...}) into the SDK's input
// schema. Properties and required go to their own fields; any other
// keyword is carried as an extra field. "type" is always "object".
func toolInputSchema(schema map[string]any) anthropic.ToolInputSchemaParam {
	p := anthropic.ToolInputSchemaParam{Properties: map[string]any{}}
	if props, ok := schema["properties"]; ok {
		p.Properties = props
	}
	switch req := schema["required"].(type) {
	case []string:
		p.Required = req
	case []any:
		for _, r := range req {
			if s, ok := r.(string); ok {
				p.Required = append(p.Required, s)
			}
		}
	}
	for k, v := range schema {
		switch k {
		case "type", "properties", "required", "$schema":
			continue
		}
		if p.ExtraFields == nil {
			p.ExtraFields = map[string]any{}
		}
		p.ExtraFields[k] = v
	}
	return p
}

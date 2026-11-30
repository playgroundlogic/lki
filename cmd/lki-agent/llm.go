package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/bedrock"
	"github.com/anthropics/anthropic-sdk-go/option"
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

// NewBedrockLLM uses Claude in Amazon Bedrock through the SDK's Mantle
// client. Empty region and profile fall back to AWS_REGION and the default
// AWS credential chain.
func NewBedrockLLM(ctx context.Context, region, profile string) (*AnthropicLLM, error) {
	return newBedrockLLM(ctx, bedrock.MantleClientConfig{AWSRegion: region, AWSProfile: profile})
}

func newBedrockLLM(ctx context.Context, cfg bedrock.MantleClientConfig, opts ...option.RequestOption) (*AnthropicLLM, error) {
	c, err := bedrock.NewMantleClient(ctx, cfg, opts...)
	if err != nil {
		return nil, fmt.Errorf("Bedrock client: %w", err)
	}
	return &AnthropicLLM{messages: &c.Messages, modelID: BedrockModelID}, nil
}

// BedrockModelID maps a Claude model ID to its Bedrock form by adding the
// "anthropic." prefix. IDs already in a Bedrock form (prefixed, a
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
				blocks = append(blocks, anthropic.NewToolResultBlock(c.ToolResultID, c.ToolResultContent, false))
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
			InputSchema: anthropic.ToolInputSchemaParam{Properties: t.InputSchema},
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

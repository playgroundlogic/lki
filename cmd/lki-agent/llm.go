package main

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/anthropics/anthropic-sdk-go"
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
}

// LLMUsage is the token usage of one model response.
type LLMUsage struct {
	InputTokens              int64
	OutputTokens             int64
	CacheCreationInputTokens int64
	CacheReadInputTokens     int64
}

type AnthropicLLM struct {
	client anthropic.Client
}

func NewAnthropicLLM() *AnthropicLLM {
	return &AnthropicLLM{client: anthropic.NewClient()}
}

func (a *AnthropicLLM) Complete(ctx context.Context, req LLMRequest) (LLMResponse, error) {
	model := req.Model
	if model == "" {
		model = string(anthropic.ModelClaudeSonnet4_6)
	}
	maxTokens := req.MaxTokens
	if maxTokens == 0 {
		maxTokens = 4096
	}

	var msgs []anthropic.MessageParam
	for _, m := range req.Messages {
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

	resp, err := a.client.Messages.New(ctx, params)
	if err != nil {
		return LLMResponse{}, fmt.Errorf("Anthropic API: %w", err)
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
		Usage: LLMUsage{
			InputTokens:              resp.Usage.InputTokens,
			OutputTokens:             resp.Usage.OutputTokens,
			CacheCreationInputTokens: resp.Usage.CacheCreationInputTokens,
			CacheReadInputTokens:     resp.Usage.CacheReadInputTokens,
		},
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

package main

import "fmt"

// Price is a model's list price in US dollars per million tokens.
type Price struct {
	InputPerMTok  float64
	OutputPerMTok float64
	// LongPromptThreshold, when > 0, is the prompt size (input tokens,
	// including cache tokens) above which the Long* rates apply.
	LongPromptThreshold int64
	LongInputPerMTok    float64
	LongOutputPerMTok   float64
}

// listPrices are Anthropic first-party API list prices (USD per MTok) as
// of 2026-11-03. They convert a currency budget into spend; override them
// with --input-usd-per-mtok / --output-usd-per-mtok when they change or
// when the model is served through a partner platform with its own prices.
var listPrices = map[string]Price{
	"claude-fable-5-2":  {InputPerMTok: 8, OutputPerMTok: 40},
	"claude-mythos-5-2": {InputPerMTok: 8, OutputPerMTok: 40},
	"claude-fable-5-1":  {InputPerMTok: 10, OutputPerMTok: 50},
	"claude-mythos-5-1": {InputPerMTok: 10, OutputPerMTok: 50},
	"claude-fable-5":    {InputPerMTok: 10, OutputPerMTok: 50},
	"claude-opus-5-5":   {InputPerMTok: 4, OutputPerMTok: 20},
	"claude-opus-5":     {InputPerMTok: 5, OutputPerMTok: 25},
	"claude-opus-4-8":   {InputPerMTok: 5, OutputPerMTok: 25},
	"claude-opus-4-7":   {InputPerMTok: 5, OutputPerMTok: 25},
	"claude-opus-4-6":   {InputPerMTok: 5, OutputPerMTok: 25},
	"claude-sonnet-5-5": {InputPerMTok: 2, OutputPerMTok: 10},
	"claude-sonnet-5":   {InputPerMTok: 2, OutputPerMTok: 10},
	"claude-sonnet-4-6": {InputPerMTok: 3, OutputPerMTok: 15},
	"claude-haiku-5-5": {InputPerMTok: 0.10, OutputPerMTok: 0.50,
		LongPromptThreshold: 100_000, LongInputPerMTok: 0.50, LongOutputPerMTok: 2.50},
	"claude-haiku-4-5": {InputPerMTok: 1, OutputPerMTok: 5},
}

// priceFor returns the price for model, with any non-zero override fields
// taking precedence.
func priceFor(model string, override Price) (Price, error) {
	p, ok := listPrices[model]
	if override.InputPerMTok > 0 && override.OutputPerMTok > 0 {
		return override, nil
	}
	if !ok {
		return Price{}, fmt.Errorf("no list price for model %q; pass --input-usd-per-mtok and --output-usd-per-mtok, or give the flight plan a token-count budget", model)
	}
	return p, nil
}

// CostCents returns the cost of one model turn in US cents.
//
// lki-agent does not enable prompt caching. If cache tokens are reported,
// they are charged at the input rate; the API bills cache writes above and
// cache reads below that rate, so an agent that caches should price its
// own usage.
func (p Price) CostCents(u LLMUsage) float64 {
	prompt := u.InputTokens + u.CacheCreationInputTokens + u.CacheReadInputTokens
	in, out := p.InputPerMTok, p.OutputPerMTok
	if p.LongPromptThreshold > 0 && prompt > p.LongPromptThreshold {
		in, out = p.LongInputPerMTok, p.LongOutputPerMTok
	}
	usd := (float64(prompt)*in + float64(u.OutputTokens)*out) / 1e6
	return usd * 100
}

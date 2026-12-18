package model

import (
	"fmt"
	"strings"

	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"
)

const tokensPerPriceUnit = 1_000_000

// ModelPrice is what the models whose names start with Prefix cost, in USD per million tokens of each kind.
type ModelPrice struct {
	Prefix          string
	InputPerM       float64
	OutputPerM      float64
	CacheReadPerM   float64
	CacheCreatePerM float64
}

// Cost is what the tokens cost in USD.
func (p *ModelPrice) Cost(tokens TokenCounts) float64 {
	return (float64(tokens.Input)*p.InputPerM +
		float64(tokens.Output)*p.OutputPerM +
		float64(tokens.CacheRead)*p.CacheReadPerM +
		float64(tokens.CacheCreate)*p.CacheCreatePerM) / tokensPerPriceUnit
}

func (p *ModelPrice) Validate() error {
	if strings.TrimSpace(p.Prefix) == "" || p.InputPerM < 0 || p.OutputPerM < 0 || p.CacheReadPerM < 0 || p.CacheCreatePerM < 0 {
		return fmt.Errorf("%w: %q", ErrBadModelPrice, p.Prefix)
	}
	return nil
}

// PriceTable prices a model by the price whose prefix is the longest start of the model's name, ignoring case.
type PriceTable struct {
	prices []*ModelPrice
}

// NewPriceTable prices models by the user's prices first and DefaultModelPrices after, so a user's price wins over a
// default one with the same prefix.
func NewPriceTable(userPrices []*ModelPrice) *PriceTable {
	prices := xslices.Map(append(append([]*ModelPrice{}, userPrices...), DefaultModelPrices()...), func(price *ModelPrice) *ModelPrice {
		normalized := *price
		normalized.Prefix = normalizeModelName(price.Prefix)
		return &normalized
	})
	return &PriceTable{prices: prices}
}

// Match returns the first of the prices with the longest prefix that starts the model's name, and false when none does.
func (t *PriceTable) Match(model string) (*ModelPrice, bool) {
	name := normalizeModelName(model)
	if name == "" {
		return nil, false
	}
	matches := xslices.Filter(t.prices, func(price *ModelPrice) bool { return strings.HasPrefix(name, price.Prefix) })
	return xslices.MaxBy(matches, func(a, b *ModelPrice) bool { return len(a.Prefix) < len(b.Prefix) })
}

func normalizeModelName(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

// DefaultModelPrices are Anthropic's list prices of the Claude models, as of December 2026. A cache write costs the
// one-hour price, the cache Claude Code writes; Claude Haiku 5.5 costs its price for prompts up to 100,000 tokens.
// Other vendors' models have no default price: model_pricing.json in the Kowalski home gives them one.
func DefaultModelPrices() []*ModelPrice {
	return []*ModelPrice{
		{Prefix: "claude-fable-5-2", InputPerM: 8, OutputPerM: 40, CacheReadPerM: 0.20, CacheCreatePerM: 16},
		{Prefix: "claude-mythos-5-2", InputPerM: 8, OutputPerM: 40, CacheReadPerM: 0.20, CacheCreatePerM: 16},
		{Prefix: "claude-fable-5-1", InputPerM: 10, OutputPerM: 50, CacheReadPerM: 0.25, CacheCreatePerM: 20},
		{Prefix: "claude-mythos-5-1", InputPerM: 10, OutputPerM: 50, CacheReadPerM: 0.25, CacheCreatePerM: 20},
		{Prefix: "claude-fable-5", InputPerM: 10, OutputPerM: 50, CacheReadPerM: 1, CacheCreatePerM: 20},
		{Prefix: "claude-mythos-5", InputPerM: 10, OutputPerM: 50, CacheReadPerM: 1, CacheCreatePerM: 20},
		{Prefix: "claude-opus-5-5", InputPerM: 4, OutputPerM: 20, CacheReadPerM: 0.20, CacheCreatePerM: 8},
		{Prefix: "claude-opus-5", InputPerM: 5, OutputPerM: 25, CacheReadPerM: 0.50, CacheCreatePerM: 10},
		{Prefix: "claude-opus-4-8", InputPerM: 5, OutputPerM: 25, CacheReadPerM: 0.50, CacheCreatePerM: 10},
		{Prefix: "claude-opus-4-7", InputPerM: 5, OutputPerM: 25, CacheReadPerM: 0.50, CacheCreatePerM: 10},
		{Prefix: "claude-opus-4-6", InputPerM: 5, OutputPerM: 25, CacheReadPerM: 0.50, CacheCreatePerM: 10},
		{Prefix: "claude-opus-4-5", InputPerM: 5, OutputPerM: 25, CacheReadPerM: 0.50, CacheCreatePerM: 10},
		{Prefix: "claude-opus-4", InputPerM: 15, OutputPerM: 75, CacheReadPerM: 1.50, CacheCreatePerM: 30},
		{Prefix: "claude-sonnet-5-5", InputPerM: 2, OutputPerM: 10, CacheReadPerM: 0.10, CacheCreatePerM: 4},
		{Prefix: "claude-sonnet-5", InputPerM: 2, OutputPerM: 10, CacheReadPerM: 0.20, CacheCreatePerM: 4},
		{Prefix: "claude-sonnet-4", InputPerM: 3, OutputPerM: 15, CacheReadPerM: 0.30, CacheCreatePerM: 6},
		{Prefix: "claude-haiku-5-5", InputPerM: 0.10, OutputPerM: 0.50, CacheReadPerM: 0.01, CacheCreatePerM: 0.20},
		{Prefix: "claude-haiku-4-5", InputPerM: 1, OutputPerM: 5, CacheReadPerM: 0.10, CacheCreatePerM: 2},
	}
}

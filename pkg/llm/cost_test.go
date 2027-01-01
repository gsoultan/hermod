// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package llm

import (
	"context"
	"strings"
	"testing"
)

// pricingBudget prices every call it records.
type pricingBudget struct{ cost Cost }

func (pricingBudget) Allow(context.Context) error { return nil }
func (b pricingBudget) Record(context.Context, CallRecord) Cost {
	return b.cost
}

type usageProvider struct{}

func (usageProvider) Name() string { return "p" }
func (usageProvider) Chat(context.Context, ChatRequest) (ChatResponse, error) {
	return ChatResponse{Text: "ok", Usage: Usage{InputTokens: 1, OutputTokens: 1}}, nil
}
func (usageProvider) Embed(context.Context, EmbedRequest) (EmbedResponse, error) {
	return EmbedResponse{Vectors: [][]float32{{1}}, Usage: Usage{InputTokens: 1}}, nil
}

// The price the budget worked out travels back with the answer, and a second,
// unpriced budget around it (the agent's token cap) does not wipe it out.
func TestWithBudget_ReturnsTheCostWithTheAnswer(t *testing.T) {
	want := Cost{Micros: 42, Currency: "USD", Priced: true}
	p := Chain(usageProvider{}, WithBudget(pricingBudget{}), WithBudget(pricingBudget{cost: want}))
	resp, err := p.Chat(t.Context(), ChatRequest{})
	if err != nil || resp.Cost != want {
		t.Fatalf("chat cost = %+v, %v; want %+v", resp.Cost, err, want)
	}
	e, err := p.(Embedder).Embed(t.Context(), EmbedRequest{})
	if err != nil || e.Cost != want {
		t.Fatalf("embed cost = %+v, %v; want %+v", e.Cost, err, want)
	}
}

func TestCostAdd(t *testing.T) {
	got := Cost{Micros: 1, Currency: "USD", Priced: true}.Add(Cost{}).Add(Cost{Micros: 2, Currency: "USD", Priced: true})
	if got != (Cost{Micros: 3, Currency: "USD", Priced: true}) {
		t.Fatalf("sum = %+v", got)
	}
}

func TestEstimateTokens(t *testing.T) {
	cases := []struct {
		name, text string
		want       int64
	}{
		{"nothing", "", 0},
		{"a short word is still a token", "a", 1},
		{"four letters a token", strings.Repeat("abcd", 100), 100},
		{"a character a token outside ASCII", "日本語", 3},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := EstimateTokens(c.text); got != c.want {
				t.Fatalf("EstimateTokens = %d, want %d", got, c.want)
			}
		})
	}
}

func TestEstimateRequestTokens_CountsEverythingSent(t *testing.T) {
	text := strings.Repeat("abcd", 10)
	bare := EstimateRequestTokens(ChatRequest{Messages: []Message{{Role: RoleUser, Text: text}}})
	full := EstimateRequestTokens(ChatRequest{
		System:         text,
		Messages:       []Message{{Role: RoleUser, Text: text}, {Role: RoleAssistant, Text: text}},
		ResponseSchema: map[string]any{"type": "object", "description": text},
	})
	if bare < 10 || full < 4*10 {
		t.Fatalf("bare = %d, full = %d; the system prompt, history and schema are sent too", bare, full)
	}
}

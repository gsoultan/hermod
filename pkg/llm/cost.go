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
	"encoding/json"
	"unicode/utf8"
)

// Cost is what a call cost, worked out from the prices its vhost set. The zero
// Cost is a call nothing priced, which is not the same as one that was free.
type Cost struct {
	// Micros is in millionths of Currency.
	Micros   int64  `json:"micros,omitempty"`
	Currency string `json:"currency,omitempty"`
	Priced   bool   `json:"priced,omitempty"`
}

// Amount is the cost in whole units of Currency, for display.
func (c Cost) Amount() float64 { return float64(c.Micros) / 1e6 }

// Add returns the sum of two costs; an unpriced one adds nothing.
func (c Cost) Add(o Cost) Cost {
	if !o.Priced {
		return c
	}
	if !c.Priced {
		return o
	}
	c.Micros += o.Micros
	if c.Currency == "" {
		c.Currency = o.Currency
	}
	return c
}

// asciiPerToken is the usual rule of thumb for English text and JSON.
const asciiPerToken = 4

// EstimateTokens guesses how many tokens text is, without asking a provider:
// about four ASCII characters a token, and one token a character in every
// other script. Each model counts its own way, so this is for showing a person
// the size of a call before it is made, never for billing or limits.
func EstimateTokens(text string) int64 {
	runes := utf8.RuneCountInString(text)
	ascii := 0
	for i := range len(text) {
		if text[i] < utf8.RuneSelf {
			ascii++
		}
	}
	return int64(runes-ascii) + int64((ascii+asciiPerToken-1)/asciiPerToken)
}

// EstimateRequestTokens guesses the input tokens of a request: the system
// prompt, every turn, the tools and the response schema.
func EstimateRequestTokens(req ChatRequest) int64 {
	n := EstimateTokens(req.System)
	for _, m := range req.Messages {
		n += EstimateTokens(m.Text)
		for _, c := range m.ToolCalls {
			n += EstimateTokens(c.Name) + EstimateTokens(string(c.Input))
		}
		for _, r := range m.ToolResults {
			n += EstimateTokens(r.Content)
		}
	}
	for _, t := range req.Tools {
		n += EstimateTokens(t.Name) + EstimateTokens(t.Description) + estimateJSON(t.Schema)
	}
	return n + estimateJSON(req.ResponseSchema)
}

func estimateJSON(v map[string]any) int64 {
	if len(v) == 0 {
		return 0
	}
	b, err := json.Marshal(v)
	if err != nil {
		return 0
	}
	return EstimateTokens(string(b))
}

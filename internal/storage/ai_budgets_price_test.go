// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package storage

import "testing"

// Providers answer with the dated snapshot of the model that was asked for, so
// a price set for the name on the provider's price page has to cover it.
func TestAIBudgetPrice_CoversDatedSnapshots(t *testing.T) {
	price := func(model string, in float64) AIModelPrice { return AIModelPrice{Model: model, InputPerMillion: in} }
	b := AIBudget{Prices: []AIModelPrice{price("*", 1), price("claude-x-4", 2), price("claude-x-4-5", 3), price("gpt-q", 4), price("gpt-q-2026-08-06", 5)}}
	cases := []struct {
		model string
		want  float64
	}{
		{"claude-x-4", 2},
		{"claude-x-4-20260514", 2},
		{"claude-x-4@20260514", 2},
		{"claude-x-4-5-20261101", 3},
		{"gpt-q-2026-11-20", 4},
		{"gpt-q-2026-08-06", 5},
		// A different model of the same family is not a snapshot.
		{"gpt-q-mini", 1},
		{"claude-x-4-6", 1},
	}
	for _, c := range cases {
		t.Run(c.model, func(t *testing.T) {
			if p, ok := b.Price(c.model); !ok || p.InputPerMillion != c.want {
				t.Fatalf("Price(%q) = %+v, %v; want input price %v", c.model, p, ok, c.want)
			}
		})
	}
}

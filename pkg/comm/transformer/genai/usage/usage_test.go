// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package usage

import (
	"testing"

	"github.com/gsoultan/hermod/pkg/comm/message"
	"github.com/gsoultan/hermod/pkg/llm"
)

func TestCount_AddsUpOnTheMessage(t *testing.T) {
	msg := message.AcquireMessage()
	Count(msg, llm.Usage{InputTokens: 10, OutputTokens: 5}, llm.Cost{Micros: 30, Currency: "EUR", Priced: true})
	Count(msg, llm.Usage{InputTokens: 1, OutputTokens: 1}, llm.Cost{})
	CountHit(msg)

	want := Usage{Calls: 2, InputTokens: 11, OutputTokens: 6, PricedCalls: 1, CostMicros: 30, Currency: "EUR", CacheHits: 1}
	if got := Of(msg); got != want {
		t.Fatalf("usage = %+v, want %+v", got, want)
	}
	md := msg.Metadata()
	if got := Read(func(k string) string { return md[k] }); got != want {
		t.Fatalf("read back from metadata = %+v, want %+v", got, want)
	}
}

// A message no AI node priced carries no cost keys, so a run with no price
// reads as unpriced rather than as free.
func TestCount_LeavesCostOutWithoutAPrice(t *testing.T) {
	msg := message.AcquireMessage()
	Count(msg, llm.Usage{InputTokens: 10}, llm.Cost{})
	for _, k := range []string{MetaCostMicros, MetaPricedCalls, MetaCurrency, MetaCacheHits} {
		if v, ok := msg.Metadata()[k]; ok {
			t.Fatalf("%s = %q on an unpriced message", k, v)
		}
	}
}

func TestSubAndAdd(t *testing.T) {
	base := Usage{Calls: 1, InputTokens: 10, PricedCalls: 1, CostMicros: 5, Currency: "USD"}
	cur := Usage{Calls: 3, InputTokens: 15, OutputTokens: 4, PricedCalls: 2, CostMicros: 9, Currency: "USD", CacheHits: 1}
	step := cur.Sub(base)
	if step != (Usage{Calls: 2, InputTokens: 5, OutputTokens: 4, PricedCalls: 1, CostMicros: 4, Currency: "USD", CacheHits: 1}) {
		t.Fatalf("Sub = %+v", step)
	}
	if got := base.Add(step); got != cur {
		t.Fatalf("Add = %+v, want %+v", got, cur)
	}
	// A step that made no priced call names no currency of its own.
	if got := base.Sub(base); got != (Usage{}) {
		t.Fatalf("a step that called nothing = %+v", got)
	}
}

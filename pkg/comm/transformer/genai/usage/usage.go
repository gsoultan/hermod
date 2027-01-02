// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

// Package usage counts the language model calls a message has been through.
//
// The counts travel in the message's metadata. Each node's trace step records
// that metadata, so a run's tokens and cost are readable from its trace.
// Counts only: no prompt, answer or key is ever written here.
package usage

import (
	"strconv"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/llm"
)

// Metadata keys a message's usage is carried under.
const (
	MetaCalls        = "_hermod_ai_calls"
	MetaInputTokens  = "_hermod_ai_input_tokens"  //nolint:gosec // a metadata key naming a token count, not a credential
	MetaOutputTokens = "_hermod_ai_output_tokens" //nolint:gosec // a metadata key naming a token count, not a credential
	MetaPricedCalls  = "_hermod_ai_priced_calls"
	MetaCostMicros   = "_hermod_ai_cost_micros"
	MetaCurrency     = "_hermod_ai_cost_currency"
	MetaCacheHits    = "_hermod_ai_cache_hits"
)

// Usage is the model usage a message has accumulated.
type Usage struct {
	Calls        int64 `json:"calls"`
	InputTokens  int64 `json:"input_tokens"`
	OutputTokens int64 `json:"output_tokens"`
	// PricedCalls is how many of Calls the vhost has a price for. CostMicros,
	// in millionths of Currency, covers those alone.
	PricedCalls int64  `json:"priced_calls,omitempty"`
	CostMicros  int64  `json:"cost_micros,omitempty"`
	Currency    string `json:"currency,omitempty"`
	// CacheHits is how many answers came from the answer cache. They are not
	// calls: none was made.
	CacheHits int64 `json:"cache_hits,omitempty"`
}

// Add returns the sum of two usages.
func (u Usage) Add(o Usage) Usage {
	out := Usage{
		Calls:        u.Calls + o.Calls,
		InputTokens:  u.InputTokens + o.InputTokens,
		OutputTokens: u.OutputTokens + o.OutputTokens,
		PricedCalls:  u.PricedCalls + o.PricedCalls,
		CostMicros:   u.CostMicros + o.CostMicros,
		CacheHits:    u.CacheHits + o.CacheHits,
		Currency:     u.Currency,
	}
	if o.Currency != "" {
		out.Currency = o.Currency
	}
	return out
}

// Sub returns what u holds beyond base: one step's share of a running total.
func (u Usage) Sub(base Usage) Usage {
	out := Usage{
		Calls:        max(u.Calls-base.Calls, 0),
		InputTokens:  max(u.InputTokens-base.InputTokens, 0),
		OutputTokens: max(u.OutputTokens-base.OutputTokens, 0),
		PricedCalls:  max(u.PricedCalls-base.PricedCalls, 0),
		CostMicros:   max(u.CostMicros-base.CostMicros, 0),
		CacheHits:    max(u.CacheHits-base.CacheHits, 0),
	}
	if out.PricedCalls > 0 {
		out.Currency = u.Currency
	}
	return out
}

// Read reads a usage out of metadata, through get.
func Read(get func(key string) string) Usage {
	num := func(key string) int64 {
		n, _ := strconv.ParseInt(get(key), 10, 64)
		return n
	}
	return Usage{
		Calls: num(MetaCalls), InputTokens: num(MetaInputTokens), OutputTokens: num(MetaOutputTokens),
		PricedCalls: num(MetaPricedCalls), CostMicros: num(MetaCostMicros), Currency: get(MetaCurrency),
		CacheHits: num(MetaCacheHits),
	}
}

// Of reads the usage msg has accumulated.
func Of(msg hermod.Message) Usage {
	return Read(func(key string) string {
		v, _ := hermod.MetadataValue(msg, key)
		return v
	})
}

// Count adds one call to the usage msg carries. A call that failed before the
// provider answered still counts as a call.
func Count(msg hermod.Message, u llm.Usage, cost llm.Cost) {
	if msg == nil {
		return
	}
	cur := Of(msg)
	set := func(key string, n int64) { msg.SetMetadata(key, strconv.FormatInt(n, 10)) }
	set(MetaCalls, cur.Calls+1)
	set(MetaInputTokens, cur.InputTokens+u.InputTokens)
	set(MetaOutputTokens, cur.OutputTokens+u.OutputTokens)
	if cost.Priced {
		set(MetaPricedCalls, cur.PricedCalls+1)
		set(MetaCostMicros, cur.CostMicros+cost.Micros)
		msg.SetMetadata(MetaCurrency, cost.Currency)
	}
}

// CountHit adds one answer given from the answer cache.
func CountHit(msg hermod.Message) {
	if msg == nil {
		return
	}
	msg.SetMetadata(MetaCacheHits, strconv.FormatInt(Of(msg).CacheHits+1, 10))
}

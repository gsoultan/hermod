// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package registry

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/comm/message"
	"github.com/gsoultan/hermod/pkg/comm/transformer/genai"
	"github.com/gsoultan/hermod/pkg/comm/transformer/genai/usage"
	"github.com/gsoultan/hermod/pkg/llm"
)

// AI budgets end to end, from where an operator sets them: a budget saved in
// the registry's store governs an ai_prompt node run through the engine's
// node path, with the registry's budget installed the way cmd/hermod installs
// it. A cap is counted from the tokens the provider reported and refuses the
// next call; the kill switch refuses the call before the provider sees it.
func TestAIBudgetGovernsAnAINodeFromStorage(t *testing.T) {
	reg := newSimRegistry(t)
	genai.SetBudget(reg.AIBudget())
	t.Cleanup(func() { genai.SetBudget(nil) })

	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model":   "served-model",
			"choices": []any{map[string]any{"message": map[string]any{"content": "ok"}, "finish_reason": "stop"}},
			"usage":   map[string]any{"prompt_tokens": 10, "completion_tokens": 5},
		})
	}))
	t.Cleanup(srv.Close)

	budgets, ok := reg.store().(storage.AIBudgetStore)
	if !ok {
		t.Fatal("the registry's store holds no AI budgets")
	}
	node := &storage.WorkflowNode{ID: "ai-1", Type: "transformation", Config: map[string]any{
		"transType": "ai_prompt", "provider": "openai_compatible", "baseUrl": srv.URL, "model": "m", "prompt": "hi",
	}}
	runNode := func() error {
		msg := message.AcquireMessage()
		defer message.ReleaseMessage(msg)
		msg.SetVHost("tenant-a")
		out, _, err := reg.RunWorkflowNodeContext(t.Context(), "wf-1", node, msg)
		for _, m := range out {
			m.Release()
		}
		return err
	}

	if err := reg.AIBudget().Save(t.Context(), storage.AIBudget{VHost: "tenant-a",
		Workflows: []storage.AIWorkflowCap{{WorkflowID: "wf-1", MonthlyTokens: 15}}}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := runNode(); err != nil {
		t.Fatalf("first call under the cap: %v", err)
	}
	err := runNode()
	var be *llm.BudgetError
	if !errors.As(err, &be) || be.Limit != llm.LimitWorkflowTokens || be.WorkflowID != "wf-1" {
		t.Fatalf("second call: err = %v, want wf-1's token cap", err)
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("provider calls = %d, want 1", n)
	}
	u, err := budgets.GetAIUsage(t.Context(), "tenant-a", storage.AIUsagePeriod(time.Now()), "wf-1")
	if err != nil || u.Tokens() != 15 || u.Calls != 1 {
		t.Fatalf("stored usage = %+v, %v; want the 15 tokens the provider reported", u, err)
	}

	if err := reg.AIBudget().Save(t.Context(), storage.AIBudget{VHost: "tenant-a", Disabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := runNode(); !errors.As(err, &be) || be.Limit != llm.LimitDisabled {
		t.Fatalf("with the kill switch on: err = %v", err)
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("the kill switch let a call through: provider calls = %d", n)
	}
}

// Cost and answer cache from where they are set: the prices in the store and
// the switch on the node, through the engine's node path, to what the message
// carries into the run history.
func TestAICostAndAnswerCacheFromStorage(t *testing.T) {
	reg := newSimRegistry(t)
	genai.SetBudget(reg.AIBudget())
	t.Cleanup(func() { genai.SetBudget(nil) })
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model":   "m-2026-11-01",
			"choices": []any{map[string]any{"message": map[string]any{"content": "ok"}, "finish_reason": "stop"}},
			"usage":   map[string]any{"prompt_tokens": 10, "completion_tokens": 5},
		})
	}))
	t.Cleanup(srv.Close)
	budget := storage.AIBudget{VHost: "tenant-a", Currency: "USD", Prices: []storage.AIModelPrice{{Model: "m", InputPerMillion: 3, OutputPerMillion: 15}}}
	if err := reg.AIBudget().Save(t.Context(), budget); err != nil {
		t.Fatal(err)
	}
	config := map[string]any{
		"transType": "ai_prompt", "provider": "openai_compatible", "baseUrl": srv.URL, "model": "m",
		"prompt": "twelve chars", "maxTokens": "100", "cacheAnswers": true,
	}
	newMsg := func() hermod.Message {
		msg := message.AcquireMessage()
		msg.SetVHost("tenant-a")
		return msg
	}
	runNode := func() (usage.Usage, error) {
		out, _, err := reg.RunWorkflowNodeContext(t.Context(), "wf-1",
			&storage.WorkflowNode{ID: "ai-1", Type: "transformation", Config: config}, newMsg())
		if err != nil {
			return usage.Usage{}, err
		}
		return usage.Of(out[0]), nil
	}
	size := func() AIEstimate {
		e, err := reg.EstimateAI(t.Context(), "ai_prompt", config, newMsg())
		if err != nil {
			t.Fatal(err)
		}
		return e
	}

	// 3 tokens in at 3, and up to 100 out at 15.
	if e := size(); !e.Priced || e.Currency != "USD" || e.MinCostMicros != 9 || e.MaxCostMicros != 1509 || e.Cached {
		t.Fatalf("estimate = %+v", e)
	}
	if calls.Load() != 0 {
		t.Fatal("the estimate called the provider")
	}
	if u, err := runNode(); err != nil || u.CostMicros != 105 || u.Currency != "USD" || u.PricedCalls != 1 {
		t.Fatalf("first run = %+v, %v; want 10x3 + 5x15", u, err)
	}
	if u, err := runNode(); err != nil || u != (usage.Usage{CacheHits: 1}) || calls.Load() != 1 {
		t.Fatalf("second run = %+v, %v after %d calls; want the kept answer", u, err, calls.Load())
	}
	if e := size(); !e.Cached || e.MaxCostMicros != 0 {
		t.Fatalf("estimate of a kept answer = %+v", e)
	}
	spent, err := reg.store().(storage.AIBudgetStore).GetAIUsage(t.Context(), "tenant-a", storage.AIUsagePeriod(time.Now()), "")
	if err != nil || spent.Calls != 1 || spent.CostMicros != 105 {
		t.Fatalf("the vhost's usage = %+v, %v", spent, err)
	}

	budget.Disabled = true
	if err := reg.AIBudget().Save(t.Context(), budget); err != nil {
		t.Fatal(err)
	}
	if _, err := runNode(); !errors.Is(err, llm.ErrBudgetExceeded) {
		t.Fatalf("with AI off, a kept answer was given: %v", err)
	}
}

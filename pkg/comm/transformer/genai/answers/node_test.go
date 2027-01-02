// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package answers_test

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/message"
	"github.com/gsoultan/hermod/pkg/comm/transformer"
	"github.com/gsoultan/hermod/pkg/comm/transformer/genai"
	"github.com/gsoultan/hermod/pkg/comm/transformer/genai/usage"
	"github.com/gsoultan/hermod/pkg/llm"
)

// model is an OpenAI-compatible endpoint that answers from a list, the last
// answer again and again, and counts what it was asked.
type model struct {
	mu      sync.Mutex
	answers []string
	finish  string
	status  int
	asked   int
	url     string
}

func newModel(t *testing.T, answers ...string) *model {
	t.Helper()
	m := &model{answers: answers, finish: "stop", status: http.StatusOK}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.asked++
		answer := m.answers[0]
		if len(m.answers) > 1 {
			m.answers = m.answers[1:]
		}
		if m.status != http.StatusOK {
			w.WriteHeader(m.status)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/embeddings") {
			_, _ = w.Write([]byte(answer))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model":   "served-model",
			"choices": []any{map[string]any{"message": map[string]any{"content": answer}, "finish_reason": m.finish}},
			"usage":   map[string]any{"prompt_tokens": 10, "completion_tokens": 5},
		})
	}))
	t.Cleanup(srv.Close)
	m.url = srv.URL
	return m
}

func (m *model) calls() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.asked
}

// config is a node on m that keeps its answers.
func (m *model) config(extra map[string]any) map[string]any {
	cfg := map[string]any{"provider": "openai_compatible", "baseUrl": m.url, "model": "m1", "cacheAnswers": true, "usageField": "u"}
	maps.Copy(cfg, extra)
	return cfg
}

func node(t *testing.T, name, vhost string, cfg, data map[string]any) (hermod.Message, error) {
	t.Helper()
	tf, ok := transformer.Get(name)
	if !ok {
		t.Fatalf("%s is not registered", name)
	}
	msg := message.AcquireMessage()
	msg.SetVHost(vhost)
	for k, v := range data {
		msg.SetData(k, v)
	}
	_, err := tf.Transform(t.Context(), msg, cfg)
	return msg, err
}

func mustNode(t *testing.T, name, vhost string, cfg, data map[string]any) hermod.Message {
	t.Helper()
	msg, err := node(t, name, vhost, cfg, data)
	if err != nil {
		t.Fatal(err)
	}
	return msg
}

type budget struct {
	mu      sync.Mutex
	refuse  error
	scopes  []llm.Scope
	records int
}

func (b *budget) Allow(ctx context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.scopes = append(b.scopes, llm.ScopeFrom(ctx))
	return b.refuse
}

func (b *budget) Record(context.Context, llm.CallRecord) llm.Cost {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.records++
	return llm.Cost{Micros: 7, Currency: "USD", Priced: true}
}

func useBudget(t *testing.T) *budget {
	t.Helper()
	b := &budget{}
	genai.SetBudget(b)
	t.Cleanup(func() { genai.SetBudget(nil) })
	return b
}

func TestNode_AsksOnceForTheSameQuestion(t *testing.T) {
	b := useBudget(t)
	m := newModel(t, "first", "second")
	cfg := m.config(map[string]any{"prompt": "About {{.topic}}"})

	fresh := mustNode(t, "ai_prompt", "a", cfg, map[string]any{"topic": "refunds"})
	kept := mustNode(t, "ai_prompt", "a", cfg, map[string]any{"topic": "refunds"})
	if m.calls() != 1 || fresh.Data()["ai_output"] != "first" || kept.Data()["ai_output"] != "first" {
		t.Fatalf("%d calls, answers %v and %v", m.calls(), fresh.Data()["ai_output"], kept.Data()["ai_output"])
	}
	if got := usage.Of(fresh); got.Calls != 1 || got.CostMicros != 7 || got.CacheHits != 0 {
		t.Fatalf("fresh usage = %+v", got)
	}
	if got := usage.Of(kept); got != (usage.Usage{CacheHits: 1}) {
		t.Fatalf("a kept answer's usage = %+v, want one hit and nothing spent", got)
	}
	u, _ := kept.Data()["u"].(map[string]any)
	if u["cached"] != true || u["input_tokens"] != int64(0) || u["model"] != "served-model" || u["cost"] != nil {
		t.Fatalf("usageField = %v", u)
	}
	if b.records != 1 {
		t.Fatalf("%d calls were counted against the budget, want 1", b.records)
	}
	mustNode(t, "ai_prompt", "a", cfg, map[string]any{"topic": "shipping"})
	if m.calls() != 2 {
		t.Fatal("another question was given the kept answer")
	}
}

func TestNode_IsOffUnlessAskedFor(t *testing.T) {
	m := newModel(t, "x")
	cfg := m.config(map[string]any{"prompt": "off", "cacheAnswers": false})
	mustNode(t, "ai_prompt", "a", cfg, nil)
	mustNode(t, "ai_prompt", "a", cfg, nil)
	if m.calls() != 2 {
		t.Fatalf("%d calls, want 2", m.calls())
	}
}

func TestNode_RefusesATTLItCannotRead(t *testing.T) {
	m := newModel(t, "x")
	_, err := node(t, "ai_prompt", "a", m.config(map[string]any{"prompt": "p", "cacheTTL": "an hour"}), nil)
	if err == nil || !strings.Contains(err.Error(), "cacheTTL") || m.calls() != 0 {
		t.Fatalf("err = %v after %d calls", err, m.calls())
	}
}

// Everything an answer depends on is part of what makes two questions the
// same. Leaving one out would hand a node another node's answer, or one
// vhost's answer to another.
func TestNode_AnythingDifferentIsAnotherQuestion(t *testing.T) {
	m := newModel(t, "x")
	base := map[string]any{"prompt": "same", "system": "s"}
	mustNode(t, "ai_prompt", "a", m.config(base), nil)
	change := func(k string, v any) map[string]any {
		cfg := m.config(base)
		cfg[k] = v
		return cfg
	}
	cases := []struct {
		name, vhost string
		cfg         map[string]any
	}{
		{"vhost", "b", m.config(base)},
		{"model", "a", change("model", "m2")},
		{"key", "a", change("apiKey", "other")},
		{"system", "a", change("system", "other")},
		{"maxTokens", "a", change("maxTokens", "99")},
		{"temperature", "a", change("temperature", "0")},
		{"jsonMode", "a", change("jsonMode", "json_object")},
		{"fallback", "a", func() map[string]any {
			cfg := change("fallbackProvider", "openai_compatible")
			cfg["fallbackBaseUrl"] = m.url
			return cfg
		}()},
	}
	for i, c := range cases {
		mustNode(t, "ai_prompt", c.vhost, c.cfg, nil)
		if m.calls() != i+2 {
			t.Errorf("%s: the answer to a different question was used", c.name)
			m.mu.Lock()
			m.asked = i + 2
			m.mu.Unlock()
		}
	}
}

// Turning AI off, or spending the budget, stops a node. An answer that is at
// hand does not change that: "AI is off" has to mean nothing from a model is
// written anywhere.
func TestNode_BudgetStopsAKeptAnswerToo(t *testing.T) {
	b := useBudget(t)
	m := newModel(t, "x")
	cfg := m.config(map[string]any{"prompt": "kill switch"})
	mustNode(t, "ai_prompt", "tenant", cfg, nil)

	b.refuse = &llm.BudgetError{Limit: llm.LimitDisabled, VHost: "tenant"}
	msg, err := node(t, "ai_prompt", "tenant", cfg, nil)
	if !errors.Is(err, llm.ErrBudgetExceeded) {
		t.Fatalf("err = %v, want the budget's", err)
	}
	if msg.Data()["ai_output"] != nil || usage.Of(msg).CacheHits != 0 {
		t.Fatalf("the refused message got %v, %+v", msg.Data(), usage.Of(msg))
	}
	if s := b.scopes[len(b.scopes)-1]; s.VHost != "tenant" {
		t.Fatalf("the hit was checked in scope %+v", s)
	}
}

func TestNode_HitsAreObservedApartFromCalls(t *testing.T) {
	var mu sync.Mutex
	var got []llm.CallRecord
	genai.SetObserver(func(_ context.Context, r llm.CallRecord) { mu.Lock(); got = append(got, r); mu.Unlock() })
	t.Cleanup(func() { genai.SetObserver(nil) })
	m := newModel(t, "x")
	cfg := m.config(map[string]any{"prompt": "observed"})
	mustNode(t, "ai_prompt", "a", cfg, nil)
	mustNode(t, "ai_prompt", "a", cfg, nil)
	if len(got) != 2 || got[0].Cached || !got[1].Cached || got[1].Model != "served-model" {
		t.Fatalf("records = %+v", got)
	}
}

// Only an answer worth giving again is kept.
func TestNode_DoesNotKeepABadAnswer(t *testing.T) {
	t.Run("cut off", func(t *testing.T) {
		m := newModel(t, "half an ans")
		m.finish = "length"
		cfg := m.config(map[string]any{"prompt": "long"})
		mustNode(t, "ai_prompt", "a", cfg, nil)
		mustNode(t, "ai_prompt", "a", cfg, nil)
		if m.calls() != 2 {
			t.Fatal("a cut-off answer was kept")
		}
	})
	t.Run("not the JSON asked for", func(t *testing.T) {
		m := newModel(t, "sorry", `{"ok":true}`)
		cfg := m.config(map[string]any{"prompt": "json", "outputMode": "json"})
		if _, err := node(t, "ai_prompt", "a", cfg, nil); err == nil {
			t.Fatal("an answer that is not JSON was accepted")
		}
		if msg := mustNode(t, "ai_prompt", "a", cfg, nil); msg.Data()["ok"] != true {
			t.Fatalf("data = %v", msg.Data())
		}
	})
	t.Run("from the fallback", func(t *testing.T) {
		main, spare := newModel(t, "main"), newModel(t, "spare")
		cfg := main.config(map[string]any{
			"prompt": "fallback", "fallbackProvider": "openai_compatible", "fallbackBaseUrl": spare.url, "fallbackModel": "s",
		})
		main.status = http.StatusServiceUnavailable
		if msg := mustNode(t, "ai_prompt", "a", cfg, nil); msg.Data()["ai_output"] != "spare" {
			t.Fatalf("data = %v", msg.Data())
		}
		main.mu.Lock()
		main.status = http.StatusOK
		main.mu.Unlock()
		if msg := mustNode(t, "ai_prompt", "a", cfg, nil); msg.Data()["ai_output"] != "main" {
			t.Fatalf("the fallback's answer outlived the outage: %v", msg.Data())
		}
	})
}

func TestNode_ExtractKeepsTheCorrectedAnswer(t *testing.T) {
	useBudget(t)
	m := newModel(t, `{"n":"x"}`, `{"n":1}`, "never")
	cfg := m.config(map[string]any{"schema": `{"type":"object","properties":{"n":{"type":"integer"}},"required":["n"]}`})
	fresh := mustNode(t, "ai_extract", "a", cfg, map[string]any{"text": "one"})
	if got := usage.Of(fresh); got.Calls != 2 || got.CostMicros != 14 {
		t.Fatalf("usage = %+v, want both attempts", got)
	}
	if u := fresh.Data()["u"].(map[string]any); u["cost"] != 14e-6 || u["input_tokens"] != int64(20) {
		t.Fatalf("usageField = %v, want both attempts", u)
	}
	kept := mustNode(t, "ai_extract", "a", cfg, map[string]any{"text": "one"})
	if m.calls() != 2 || kept.Data()["n"] != float64(1) {
		t.Fatalf("%d calls, n = %v", m.calls(), kept.Data()["n"])
	}
}

func TestNode_ClassifyAppliesItsThresholdToAKeptAnswer(t *testing.T) {
	m := newModel(t, `{"label":"spam","confidence":0.6,"reason":"r"}`)
	classify := func(threshold string) string {
		msg := message.AcquireMessage()
		msg.SetData("text", "win money")
		c, err := genai.Classify(t.Context(), msg, m.config(map[string]any{"labels": "spam, ham", "threshold": threshold}))
		if err != nil {
			t.Fatal(err)
		}
		return c.Label
	}
	// The threshold is not part of the question, so the answer is kept, and
	// it is read under the threshold the node has now.
	if a, b := classify("0.5"), classify("0.9"); a != "spam" || b != genai.UnsureLabel || m.calls() != 1 {
		t.Fatalf("labels %q and %q after %d calls", a, b, m.calls())
	}
}

func TestNode_EmbeddingsAreKept(t *testing.T) {
	m := newModel(t, `{"data":[{"index":0,"embedding":[0.5,0.25]}],"usage":{"prompt_tokens":3}}`)
	cfg := m.config(map[string]any{"text": "hello"})
	mustNode(t, "ai_embed", "a", cfg, nil)
	kept := mustNode(t, "ai_embed", "a", cfg, nil)
	v, _ := kept.Data()["embedding"].([]float32)
	if m.calls() != 1 || len(v) != 2 || v[0] != 0.5 {
		t.Fatalf("%d calls, vector %v", m.calls(), kept.Data()["embedding"])
	}
	if got := usage.Of(kept); got != (usage.Usage{CacheHits: 1}) {
		t.Fatalf("usage = %+v", got)
	}
}

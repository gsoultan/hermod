// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package genai

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/message"
	"github.com/gsoultan/hermod/pkg/comm/transformer"
	"github.com/gsoultan/hermod/pkg/comm/transformer/genai/estimate"
	"github.com/gsoultan/hermod/pkg/llm/connections"
)

type fakeConnections struct {
	byVHost map[string]connections.Settings
	err     error
}

func (f fakeConnections) AISettings(_ context.Context, vhost string) (connections.Settings, error) {
	return f.byVHost[vhost], f.err
}

func useConnections(t *testing.T, c Connections) {
	t.Helper()
	SetConnections(c)
	t.Cleanup(func() { SetConnections(nil) })
}

// runIn runs an AI Prompt node on a message of one vhost.
func runIn(t *testing.T, vhost string, config map[string]any) (hermod.Message, error) {
	t.Helper()
	tr, ok := transformer.Get("ai_prompt")
	if !ok {
		t.Fatal("ai_prompt is not registered")
	}
	msg := message.AcquireMessage()
	msg.SetVHost(vhost)
	return tr.Transform(t.Context(), msg, config)
}

func saved(f *fakeLLM, name string) connections.Connection {
	return connections.Connection{Name: name, Provider: "openai_compatible", BaseURL: f.srv.URL, Model: "saved-model"}
}

func TestSavedConnection_SuppliesTheProviderAndTheModel(t *testing.T) {
	f := newFakeLLM(t, "hi")
	other := newFakeLLM(t, "wrong server")
	useConnections(t, fakeConnections{byVHost: map[string]connections.Settings{
		"tenant-a": {Connections: []connections.Connection{saved(f, "main")}},
	}})

	// The node's own leftovers, from before it used a saved connection, must
	// not be mixed into it.
	if _, err := runIn(t, "tenant-a", map[string]any{
		"prompt": "x", "connection": "main", "provider": "openai", "baseUrl": other.srv.URL, "apiKey": "old",
	}); err != nil {
		t.Fatal(err)
	}
	if f.calls() != 1 || other.calls() != 0 {
		t.Fatalf("saved server called %d times, the node's old one %d", f.calls(), other.calls())
	}
	if got := f.bodies[f.calls()-1]["model"]; got != "saved-model" {
		t.Errorf("model = %v, want the connection's", got)
	}

	if _, err := runIn(t, "tenant-a", map[string]any{"prompt": "x", "connection": "main", "model": "node-model"}); err != nil {
		t.Fatal(err)
	}
	if got := f.bodies[f.calls()-1]["model"]; got != "node-model" {
		t.Errorf("model = %v, want the node's own", got)
	}
}

func TestSavedConnection_IsTheVHostsOwn(t *testing.T) {
	f := newFakeLLM(t, "hi")
	useConnections(t, fakeConnections{byVHost: map[string]connections.Settings{
		"tenant-a": {Connections: []connections.Connection{saved(f, "main")}},
	}})
	_, err := runIn(t, "tenant-b", map[string]any{"prompt": "x", "connection": "main"})
	if err == nil || !strings.Contains(err.Error(), "main") {
		t.Fatalf("err = %v, want one naming the missing connection", err)
	}
	if f.calls() != 0 {
		t.Fatal("another vhost's connection was used")
	}
}

func TestSavedConnection_AsTheFallback(t *testing.T) {
	down, up := &fakeLLM{}, newFakeLLM(t, "from the fallback")
	down.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }))
	t.Cleanup(down.srv.Close)
	useConnections(t, fakeConnections{byVHost: map[string]connections.Settings{
		"tenant-a": {Connections: []connections.Connection{saved(down, "main"), saved(up, "spare")}},
	}})
	if _, err := runIn(t, "tenant-a", map[string]any{"prompt": "x", "connection": "main", "fallbackConnection": "spare"}); err != nil {
		t.Fatal(err)
	}
	if up.calls() != 1 {
		t.Fatalf("fallback called %d times", up.calls())
	}
}

// The rule holds for every way a step can name a model, and holds before
// anything is sent.
func TestResidency_RefusesBeforeSending(t *testing.T) {
	f := newFakeLLM(t, "hi")
	rule := connections.Policy{Restricted: true}
	useConnections(t, fakeConnections{byVHost: map[string]connections.Settings{
		"tenant-a": {Residency: rule, Connections: []connections.Connection{
			saved(f, "here"),
			{Name: "hosted", Provider: "openai", APIKey: "{{secret.X}}", Model: "gpt-5"},
		}},
	}})
	refused := map[string]map[string]any{
		"an inline provider":  {"provider": "openai", "apiKey": "k", "model": "m"},
		"a saved connection":  {"connection": "hosted"},
		"an inline fallback":  {"connection": "here", "fallbackProvider": "gemini", "fallbackApiKey": "k"},
		"a saved fallback":    {"connection": "here", "fallbackConnection": "hosted"},
		"a cloud model":       {"connection": "here", "model": "glm-4.6:cloud"},
		"a cloud fallback's":  {"connection": "here", "fallbackConnection": "here", "fallbackModel": "glm-4.6:cloud"},
		"a public compatible": {"provider": "openai_compatible", "baseUrl": "https://llm.example.com/v1"},
	}
	for name, config := range refused {
		config["prompt"] = "x"
		_, err := runIn(t, "tenant-a", config)
		var re *connections.ResidencyError
		if !errors.As(err, &re) {
			t.Errorf("%s: err = %v, want a residency refusal", name, err)
		}
	}
	if f.calls() != 0 {
		t.Fatalf("%d calls were sent by refused steps", f.calls())
	}
	if _, err := runIn(t, "tenant-a", map[string]any{"prompt": "x", "connection": "here"}); err != nil {
		t.Errorf("a self-hosted connection was refused: %v", err)
	}
	// Another vhost has no rule.
	if _, err := runIn(t, "tenant-b", f.config(map[string]any{"prompt": "x"})); err != nil {
		t.Errorf("a vhost with no rule was refused: %v", err)
	}
}

func TestResidency_UnreadableRuleRefuses(t *testing.T) {
	f := newFakeLLM(t, "hi")
	useConnections(t, fakeConnections{err: errors.New("database is down")})
	if _, err := runIn(t, "tenant-a", f.config(map[string]any{"prompt": "x"})); err == nil {
		t.Fatal("a call went out while the vhost's rule could not be read")
	}
	if f.calls() != 0 {
		t.Fatal("the provider was called")
	}
}

// One connection's limit is one limit, whichever model each step asks for.
func TestSavedConnection_SharesItsLimit(t *testing.T) {
	f := newFakeLLM(t, "hi")
	c := saved(f, "main")
	c.MaxConcurrency = 1
	s := connections.Settings{Connections: []connections.Connection{c}}
	a, err := resolveSpec(map[string]any{"connection": "main", "model": "a"}, nil, "", "tenant-a", s)
	if err != nil {
		t.Fatal(err)
	}
	b, err := resolveSpec(map[string]any{"connection": "main", "model": "b"}, nil, "", "tenant-a", s)
	if err != nil {
		t.Fatal(err)
	}
	other, err := resolveSpec(map[string]any{"connection": "main"}, nil, "", "tenant-b", s)
	if err != nil {
		t.Fatal(err)
	}
	if a.Slots == nil || a.Slots != b.Slots {
		t.Error("two steps on one connection have separate limits")
	}
	if other.Slots == a.Slots {
		t.Error("two vhosts share one limit")
	}
}

// The answer cache and the estimate read the connection on their own, so they
// have to read a saved one too.
func TestSavedConnection_IsSizedAndKept(t *testing.T) {
	f := newFakeLLM(t, "first", "second")
	hosted := connections.Connection{Name: "main", Provider: "openai_compatible", BaseURL: f.srv.URL, Model: "glm-4.6:cloud"}
	settings := func(p connections.Policy) fakeConnections {
		return fakeConnections{byVHost: map[string]connections.Settings{
			"tenant-kept": {Residency: p, Connections: []connections.Connection{hosted}},
		}}
	}
	useConnections(t, settings(connections.Policy{}))
	cfg := map[string]any{"prompt": "same question", "connection": "main", "cacheAnswers": true}

	msg := message.AcquireMessage()
	msg.SetVHost("tenant-kept")
	size, err := Size(t.Context(), "ai_prompt", cfg, msg)
	if err != nil || size.Provider != "openai_compatible" || size.Model != "glm-4.6:cloud" || size.Cached {
		t.Fatalf("Size = %+v, %v; want the connection's provider and model", size, err)
	}
	for range 2 {
		got, err := runIn(t, "tenant-kept", cfg)
		if err != nil || got.Data()["ai_output"] != "first" {
			t.Fatalf("got %v, %v", got, err)
		}
	}
	if f.calls() != 1 {
		t.Fatalf("%d calls, want the second answer from the cache", f.calls())
	}

	// A rule set after the answer was kept stops it like any other call.
	SetConnections(settings(connections.Policy{Restricted: true}))
	var refused *connections.ResidencyError
	if _, err := runIn(t, "tenant-kept", cfg); !errors.As(err, &refused) {
		t.Fatalf("err = %v, want the residency rule's", err)
	}
	if _, err := Size(t.Context(), "ai_prompt", cfg, msg); !errors.As(err, &refused) || errors.Is(err, estimate.ErrCaptured) {
		t.Fatalf("Size err = %v, want the residency rule's", err)
	}
}

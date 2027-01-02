// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package connect

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gsoultan/hermod/pkg/llm"
)

func TestBuild_Kinds(t *testing.T) {
	cases := map[string]string{
		"anthropic": "anthropic", "claude": "anthropic",
		"openai": "openai", "chatgpt": "openai",
		"gemini": "gemini", "google": "gemini",
		"deepseek": "deepseek", "ollama": "ollama", "mistral": "mistral",
		"groq": "groq", "openrouter": "openrouter", "together": "together", "xai": "xai",
	}
	for kind, want := range cases {
		p, err := Build(Spec{Kind: kind, APIKey: "k"})
		if err != nil {
			t.Errorf("%s: %v", kind, err)
			continue
		}
		if p.Name() != want {
			t.Errorf("%s: Name() = %q, want %q", kind, p.Name(), want)
		}
	}
}

// A mimir-server is an OpenAI-compatible endpoint under /v1 of the server's
// own address: the kind takes the address, adds /v1 itself, and needs the
// server's API key, since a mimir server answers no one anonymously.
func TestBuild_MimirSpeaksOpenAIUnderV1OfTheServer(t *testing.T) {
	var path, auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, auth = r.URL.Path, r.Header.Get("Authorization")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"hi"}}]}`)
	}))
	defer srv.Close()

	if _, err := Build(Spec{Kind: "mimir", BaseURL: srv.URL}); err == nil {
		t.Error("mimir without an API key accepted")
	}
	if _, err := Build(Spec{Kind: "mimir", APIKey: "mimir_k"}); err == nil {
		t.Error("mimir without the server's address accepted")
	}
	for _, base := range []string{srv.URL, srv.URL + "/", srv.URL + "/v1"} {
		p, err := Build(Spec{Kind: "mimir", BaseURL: base, APIKey: "mimir_k", Retry: &llm.RetryPolicy{MaxAttempts: 1}})
		if err != nil {
			t.Fatalf("%s: %v", base, err)
		}
		if p.Name() != "mimir" {
			t.Errorf("Name() = %q", p.Name())
		}
		if _, err := p.Chat(context.Background(), llm.ChatRequest{Model: "handbook", Messages: []llm.Message{{Role: llm.RoleUser, Text: "hi"}}}); err != nil {
			t.Fatalf("%s: chat: %v", base, err)
		}
		if path != "/v1/chat/completions" || auth != "Bearer mimir_k" {
			t.Errorf("%s: asked %s with %q, want /v1/chat/completions with the key", base, path, auth)
		}
	}
}

func TestBuild_Rejects(t *testing.T) {
	if _, err := Build(Spec{Kind: "nope"}); err == nil {
		t.Error("unknown kind accepted")
	}
	if _, err := Build(Spec{Kind: "openai_compatible"}); err == nil {
		t.Error("openai_compatible without a base URL accepted")
	}
	if _, err := Build(Spec{Kind: "openai"}); err == nil {
		t.Error("a hosted provider without an API key accepted")
	}
	if _, err := Build(Spec{Kind: "ollama"}); err != nil {
		t.Errorf("ollama needs no key: %v", err)
	}
}

func TestBuild_OpenAICompatibleUsesBaseURLAndRetries(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
			t.Errorf("path = %q", r.URL.Path)
		}
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": "ok"}, "finish_reason": "stop"}}})
	}))
	defer srv.Close()

	p, err := Build(Spec{Kind: "openai_compatible", Name: "vllm", BaseURL: srv.URL, Retry: &llm.RetryPolicy{MaxAttempts: 2}})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := p.Chat(t.Context(), llm.ChatRequest{Model: "m", Messages: []llm.Message{{Role: llm.RoleUser, Text: "q"}}})
	if err != nil || resp.Text != "ok" || calls.Load() != 2 {
		t.Fatalf("resp=%+v err=%v calls=%d", resp, err, calls.Load())
	}
	if p.Name() != "vllm" {
		t.Errorf("Name() = %q", p.Name())
	}
}

func TestBuild_FallbackChain(t *testing.T) {
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) }))
	defer down.Close()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": "from-fallback"}, "finish_reason": "stop"}}})
	}))
	defer up.Close()

	p, err := Build(Spec{
		Kind: "openai_compatible", BaseURL: down.URL, Retry: &llm.RetryPolicy{MaxAttempts: 1},
		Fallbacks: []Spec{{Kind: "openai_compatible", BaseURL: up.URL, Model: "fb-model"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := p.Chat(t.Context(), llm.ChatRequest{Model: "primary-model", Messages: []llm.Message{{Role: llm.RoleUser, Text: "q"}}})
	if err != nil || resp.Text != "from-fallback" {
		t.Fatalf("resp=%+v err=%v", resp, err)
	}
}

// The cloud platforms need more than a key: Bedrock its region, Vertex its
// location and a service account key.
func TestBuild_CloudPlatforms(t *testing.T) {
	var path, auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, auth = r.URL.Path, r.Header.Get("Authorization")
		_, _ = io.WriteString(w, `{"output":{"message":{"role":"assistant","content":[{"text":"hi"}]}},"stopReason":"end_turn"}`)
	}))
	defer srv.Close()

	p, err := Build(Spec{Kind: "bedrock", Region: "eu-west-1", BaseURL: srv.URL, APIKey: "k", Model: "amazon.nova-lite-v1:0"})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := p.Chat(t.Context(), llm.ChatRequest{Messages: []llm.Message{{Role: llm.RoleUser, Text: "q"}}})
	if err != nil || resp.Text != "hi" || p.Name() != "bedrock" {
		t.Fatalf("%s answered %+v, %v", p.Name(), resp, err)
	}
	if !strings.Contains(path, "amazon.nova-lite-v1") || auth != "Bearer k" {
		t.Errorf("asked %s with %q", path, auth)
	}

	for name, s := range map[string]Spec{
		"bedrock without a region":  {Kind: "bedrock", APIKey: "k"},
		"bedrock without a key":     {Kind: "bedrock", Region: "eu-west-1"},
		"vertex without a location": {Kind: "vertex", APIKey: "{}"},
		"vertex with an API key":    {Kind: "vertex", Region: "europe-west4", APIKey: "AIza-not-an-account"},
	} {
		if _, err := Build(s); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

// Connections that share Slots share one concurrency limit, however many
// providers were built from them.
func TestBuild_SharedSlots(t *testing.T) {
	var inFlight, most atomic.Int32
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := inFlight.Add(1)
		if n > 1 {
			most.Store(n)
		} else {
			most.CompareAndSwap(0, n)
		}
		<-release
		inFlight.Add(-1)
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"ok"}}]}`)
	}))
	defer srv.Close()

	slots := llm.NewSlots(1)
	done := make(chan error, 2)
	for _, model := range []string{"a", "b"} {
		p, err := Build(Spec{Kind: "openai_compatible", BaseURL: srv.URL, Model: model, Slots: slots})
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			_, err := p.Chat(context.Background(), llm.ChatRequest{Messages: []llm.Message{{Role: llm.RoleUser, Text: "q"}}})
			done <- err
		}()
	}
	release <- struct{}{}
	release <- struct{}{}
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if most.Load() != 1 {
		t.Errorf("%d calls ran at once through one slot", most.Load())
	}
}

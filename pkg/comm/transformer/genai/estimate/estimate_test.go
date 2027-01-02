// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package estimate_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/gsoultan/hermod/pkg/comm/message"
	"github.com/gsoultan/hermod/pkg/comm/transformer/genai"
	"github.com/gsoultan/hermod/pkg/comm/transformer/genai/estimate"
	"github.com/gsoultan/hermod/pkg/comm/transformer/genai/usage"
)

func TestSize_MakesNoCall(t *testing.T) {
	var asked atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		_, _ = w.Write([]byte(`{"model":"m1","choices":[{"message":{"content":"{\"label\":\"a\",\"confidence\":1,\"reason\":\"\"}"},"finish_reason":"stop"}]}`))
	}))
	t.Cleanup(srv.Close)
	conn := func(extra map[string]any) map[string]any {
		cfg := map[string]any{"provider": "openai_compatible", "baseUrl": srv.URL, "model": "m1"}
		for k, v := range extra {
			cfg[k] = v
		}
		return cfg
	}
	cases := []struct {
		name, node string
		cfg        map[string]any
		want       estimate.Call
	}{
		{"the message's fields are counted", "ai_prompt", conn(map[string]any{"prompt": "{{.text}}"}),
			estimate.Call{Provider: "openai_compatible", Model: "m1", InputTokens: 10, MaxOutputTokens: 4096}},
		{"the node's own cap", "ai_prompt", conn(map[string]any{"prompt": "{{.text}}", "maxTokens": "50"}),
			estimate.Call{Provider: "openai_compatible", Model: "m1", InputTokens: 10, MaxOutputTokens: 50}},
		{"an embedding has no answer to cap", "ai_embed", conn(map[string]any{"inputField": "text"}),
			estimate.Call{Provider: "openai_compatible", Model: "m1", InputTokens: 10}},
		{"an alias and the provider's own model", "ai_prompt", map[string]any{"provider": "chatgpt", "apiKey": "k", "prompt": "{{.text}}"},
			estimate.Call{Provider: "openai", InputTokens: 10, MaxOutputTokens: 4096}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			msg := message.AcquireMessage()
			msg.SetData("text", "forty characters of text, which are here")
			got, err := genai.Size(t.Context(), c.node, c.cfg, msg)
			if err != nil || got != c.want {
				t.Fatalf("Size = %+v, %v; want %+v", got, err, c.want)
			}
			if u := usage.Of(msg); u != (usage.Usage{}) {
				t.Fatalf("sizing was counted as usage: %+v", u)
			}
		})
	}
	t.Run("extract and classify", func(t *testing.T) {
		for node, cfg := range map[string]map[string]any{
			"ai_extract":  conn(map[string]any{"schema": `{"type":"object"}`}),
			"ai_classify": conn(map[string]any{"labels": "a,b"}),
		} {
			msg := message.AcquireMessage()
			msg.SetData("text", "x")
			got, err := genai.Size(t.Context(), node, cfg, msg)
			if err != nil || got.InputTokens == 0 || got.MaxOutputTokens == 0 {
				t.Errorf("%s: %+v, %v", node, got, err)
			}
		}
	})
	if asked.Load() != 0 {
		t.Fatalf("sizing made %d calls", asked.Load())
	}
	t.Run("an answer already kept", func(t *testing.T) {
		msg := message.AcquireMessage()
		cfg := conn(map[string]any{"labels": "a,b", "cacheAnswers": true})
		if got, _ := genai.Size(t.Context(), "ai_classify", cfg, msg); got.Cached {
			t.Fatal("cached before it was asked")
		}
		if _, err := genai.Classify(t.Context(), msg, cfg); err != nil {
			t.Fatal(err)
		}
		// Classify wrote its label on that message; the next one is new.
		if got, err := genai.Size(t.Context(), "ai_classify", cfg, message.AcquireMessage()); err != nil || !got.Cached {
			t.Fatalf("Size = %+v, %v; want cached", got, err)
		}
	})
}

// Sizing runs the node's own code, so only nodes that stop at the call may be
// sized: any other would run for real.
func TestSize_RefusesANodeItCannotStop(t *testing.T) {
	for _, node := range []string{"mapping", "ai_agent", "ai_retrieve", "http_lookup", ""} {
		if _, err := genai.Size(t.Context(), node, nil, message.AcquireMessage()); !errors.Is(err, estimate.ErrUnsupported) {
			t.Errorf("%q: err = %v, want ErrUnsupported", node, err)
		}
	}
}

func TestSize_ReportsWhatTheNodeWould(t *testing.T) {
	if _, err := genai.Size(t.Context(), "ai_prompt", map[string]any{"provider": "openai", "apiKey": "k"}, message.AcquireMessage()); err == nil {
		t.Fatal("a node with no prompt was sized")
	}
}

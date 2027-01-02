// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package ai

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/gsoultan/hermod/pkg/comm/message"
	"github.com/gsoultan/hermod/pkg/comm/transformer"
	"github.com/gsoultan/hermod/pkg/comm/transformer/genai"
	"github.com/gsoultan/hermod/pkg/llm/connections"
)

type ruleSource connections.Settings

func (r ruleSource) AISettings(context.Context, string) (connections.Settings, error) {
	return connections.Settings(r), nil
}

// The two older AI steps call their server themselves, and used to be a way
// round the vhost's data residency rule.
func TestOlderAIStepsKeepTheResidencyRule(t *testing.T) {
	genai.SetConnections(ruleSource{Residency: connections.Policy{Restricted: true}})
	t.Cleanup(func() { genai.SetConnections(nil) })
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"a\":1}"}}]}`))
	}))
	t.Cleanup(srv.Close)

	for _, name := range []string{"ai_enrichment", "ai_mapper"} {
		step, ok := transformer.Get(name)
		if !ok {
			t.Fatalf("%s is not registered", name)
		}
		for config, want := range map[string]bool{"": false, "https://llm.example.com/v1/chat/completions": false, srv.URL: true} {
			msg := message.AcquireMessage()
			msg.SetVHost("tenant-a")
			_, err := step.Transform(t.Context(), msg, map[string]any{"provider": "openai", "endpoint": config, "prompt": "x"})
			var re *connections.ResidencyError
			if refused := errors.As(err, &re); refused == want {
				t.Errorf("%s to %q: err = %v, want allowed = %v", name, config, err, want)
			}
		}
	}
	if calls.Load() != 2 {
		t.Errorf("the allowed server was called %d times, want 2", calls.Load())
	}
}

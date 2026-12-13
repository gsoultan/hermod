// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package discord

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/message"
)

func record(t *testing.T, id string) hermod.Message {
	t.Helper()
	m := message.AcquireMessage()
	t.Cleanup(func() { message.ReleaseMessage(m) })
	m.SetID(id)
	m.SetPayload([]byte("order ready"))
	return m
}

// Through the bot API a continuing send carries a nonce Discord enforces,
// the same on every attempt at one record, so a retry returns the first
// message instead of posting a second.
func TestBotWriteAnswerSendsAnEnforcedNonce(t *testing.T) {
	var mu sync.Mutex
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		mu.Lock()
		bodies = append(bodies, b)
		mu.Unlock()
		_, _ = w.Write([]byte(`{"id":"111","channel_id":"222","content":"order ready"}`))
	}))
	defer srv.Close()
	s := NewDiscordSink("", "tok", "222", nil)
	s.baseURL = srv.URL

	msg := record(t, "order-42")
	got, err := s.WriteAnswer(t.Context(), msg)
	if err != nil {
		t.Fatal(err)
	}
	if got["message_id"] != "111" || got["channel_id"] != "222" {
		t.Errorf("answer = %v", got)
	}
	if _, err := s.WriteAnswer(t.Context(), msg); err != nil {
		t.Fatal(err)
	}
	if len(bodies) != 2 || bodies[0]["enforce_nonce"] != true || bodies[0]["nonce"] == "" ||
		bodies[0]["nonce"] != bodies[1]["nonce"] || len(bodies[0]["nonce"].(string)) > 25 {
		t.Errorf("bodies = %v, want the same enforced nonce of at most 25 characters", bodies)
	}

	// A plain write is unchanged: no nonce.
	if err := s.Write(t.Context(), msg); err != nil {
		t.Fatal(err)
	}
	if _, ok := bodies[2]["nonce"]; ok {
		t.Errorf("a plain write sent a nonce: %v", bodies[2])
	}
}

func TestWebhookWriteAnswerWaitsForTheMessage(t *testing.T) {
	var query string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		_, _ = w.Write([]byte(`{"id":"9","channel_id":"8"}`))
	}))
	defer srv.Close()
	s := NewDiscordSink(srv.URL+"/api/webhooks/1/abc?thread_id=5", "", "", nil)
	got, err := s.WriteAnswer(t.Context(), record(t, "r-1"))
	if err != nil {
		t.Fatal(err)
	}
	if got["message_id"] != "9" || query != "thread_id=5&wait=true" {
		t.Errorf("answer = %v, query %q", got, query)
	}
}

// A webhook takes no nonce: a send that went out and got no answer may be in
// the channel, so it is not retried.
func TestWebhookWriteAnswerDoesNotRetryAnUnansweredSend(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if conn, _, err := w.(http.Hijacker).Hijack(); err == nil {
			_ = conn.Close()
		}
	}))
	defer srv.Close()
	s := NewDiscordSink(srv.URL+"/api/webhooks/1/abc", "", "", nil)
	_, err := s.WriteAnswer(t.Context(), record(t, "r-1"))
	if !errors.Is(err, hermod.ErrOutcomeUnknown) {
		t.Fatalf("err = %v, want an unknown outcome", err)
	}

	// The bot API's nonce makes the same failure safe to retry.
	b := NewDiscordSink("", "tok", "1", nil)
	b.baseURL = srv.URL
	if _, err := b.WriteAnswer(t.Context(), record(t, "r-1")); err == nil || errors.Is(err, hermod.ErrPermanent) {
		t.Errorf("bot err = %v, want a retryable error", err)
	}
}

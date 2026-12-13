// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package slack

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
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

func hangUp(w http.ResponseWriter) {
	if conn, _, err := w.(http.Hijacker).Hijack(); err == nil {
		_ = conn.Close()
	}
}

func TestWriteAnswerReturnsTheMessageAndMarksIt(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(`{"ok":true,"channel":"C1","ts":"1700000000.000100"}`))
	}))
	defer srv.Close()
	s := NewSlackSink("", "xoxb", "C1", nil)
	s.baseURL = srv.URL
	got, err := s.WriteAnswer(t.Context(), record(t, "order-42"))
	if err != nil {
		t.Fatal(err)
	}
	if got["ts"] != "1700000000.000100" || got["channel"] != "C1" {
		t.Errorf("answer = %v", got)
	}
	meta, _ := body["metadata"].(map[string]any)
	payload, _ := meta["event_payload"].(map[string]any)
	if meta["event_type"] != sendEventType || payload["key"] != "order-42" {
		t.Errorf("metadata = %v", body["metadata"])
	}
}

// A send that went out and got no answer may be in the channel. The retry
// finds it there and answers with it, instead of posting a second message.
func TestARetryAfterAnUnansweredSendFindsTheFirstMessage(t *testing.T) {
	var posts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/chat.postMessage":
			posts.Add(1)
			hangUp(w) // it was posted; the answer was lost
		case "/conversations.history":
			_, _ = w.Write([]byte(`{"ok":true,"messages":[
				{"ts":"1.1","metadata":{"event_type":"other","event_payload":{"key":"order-42"}}},
				{"ts":"2.2","metadata":{"event_type":"hermod_send","event_payload":{"key":"order-42"}}}]}`))
		}
	}))
	defer srv.Close()
	s := NewSlackSink("", "xoxb", "C1", nil)
	s.baseURL = srv.URL
	msg := record(t, "order-42")

	if _, err := s.WriteAnswer(t.Context(), msg); err == nil || errors.Is(err, hermod.ErrPermanent) {
		t.Fatalf("first attempt err = %v, want a retryable error", err)
	}
	got, err := s.WriteAnswer(t.Context(), msg)
	if err != nil {
		t.Fatal(err)
	}
	if got["ts"] != "2.2" || posts.Load() != 1 {
		t.Errorf("answer = %v after %d posts, want the first message and one post", got, posts.Load())
	}
}

// Without the history scope the retry cannot tell, so it does not post again.
func TestARetryThatCannotSearchIsUnknown(t *testing.T) {
	var posts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/chat.postMessage":
			posts.Add(1)
			hangUp(w)
		case "/conversations.history":
			_, _ = w.Write([]byte(`{"ok":false,"error":"missing_scope"}`))
		}
	}))
	defer srv.Close()
	s := NewSlackSink("", "xoxb", "C1", nil)
	s.baseURL = srv.URL
	msg := record(t, "order-42")
	_, _ = s.WriteAnswer(t.Context(), msg)
	_, err := s.WriteAnswer(t.Context(), msg)
	if !errors.Is(err, hermod.ErrOutcomeUnknown) || posts.Load() != 1 {
		t.Errorf("err = %v after %d posts, want unknown and one post", err, posts.Load())
	}
}

func TestAWebhookSendThatGoesUnansweredIsUnknown(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hangUp(w) }))
	defer srv.Close()
	s := NewSlackSink(srv.URL+"/services/T/B/x", "", "", nil)
	if _, err := s.WriteAnswer(t.Context(), record(t, "r")); !errors.Is(err, hermod.ErrOutcomeUnknown) {
		t.Errorf("err = %v", err)
	}
	// A plain write keeps its old behaviour.
	if err := s.Write(t.Context(), record(t, "r")); err == nil || errors.Is(err, hermod.ErrPermanent) {
		t.Errorf("Write err = %v", err)
	}
}

func TestDoubtsAreBounded(t *testing.T) {
	var d doubts
	for i := range maxDoubts {
		if !d.add(string(rune(i + 1000))) {
			t.Fatalf("refused key %d below the bound", i)
		}
	}
	if d.add("one more") {
		t.Error("held a key past the bound")
	}
	d.drop(string(rune(1000)))
	if !d.add("one more") {
		t.Error("refused a key after one was let go")
	}
}

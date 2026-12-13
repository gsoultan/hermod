// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package telegram

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/message"
)

// hangUp takes the request and drops the connection without an answer: the
// message may be in the chat, and the Bot API has no idempotency key.
func hangUp(t *testing.T, calls *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			_ = conn.Close()
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// A continuing Telegram send whose answer never came is not retried: a
// retry would post the message a second time. It takes the Failed output as
// "unknown" instead.
func TestWriteAnswerDoesNotRetryAnUnansweredSend(t *testing.T) {
	var calls atomic.Int32
	s := NewTelegramSink("123:abc", "5", nil)
	s.SetBaseURL(hangUp(t, &calls).URL)
	msg := message.AcquireMessage()
	defer message.ReleaseMessage(msg)
	msg.SetPayload([]byte("hello"))

	_, err := s.WriteAnswer(t.Context(), msg)
	if !errors.Is(err, hermod.ErrOutcomeUnknown) || !errors.Is(err, hermod.ErrPermanent) {
		t.Fatalf("err = %v, want an unknown outcome", err)
	}
	if hermod.FailureCode(err) != "unknown" {
		t.Errorf("FailureCode = %q", hermod.FailureCode(err))
	}

	// A plain write keeps its old behaviour: an ordinary error, retried as before.
	if err := s.Write(t.Context(), msg); err == nil || errors.Is(err, hermod.ErrPermanent) {
		t.Errorf("Write err = %v, want a retryable error", err)
	}
}

// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package http

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gsoultan/hermod/pkg/comm/message"
)

func answerFrom(t *testing.T, contentType, body string) map[string]any {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	sink := NewHttpSink(srv.URL, nil, nil)
	msg := message.AcquireMessage()
	t.Cleanup(func() { message.ReleaseMessage(msg) })
	msg.SetPayload([]byte(`{"n":1}`))
	got, err := sink.WriteAnswer(t.Context(), msg)
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	return got
}

// TestWriteAnswerReportsStatusAndJSONBody: a JSON reply is passed on as data,
// so the next step can read a field the receiver assigned.
func TestWriteAnswerReportsStatusAndJSONBody(t *testing.T) {
	got := answerFrom(t, "application/json; charset=utf-8", `{"id":"ord_9","ok":true}`)
	body, _ := got["body"].(map[string]any)
	if got["status_code"] != 201 || body["id"] != "ord_9" {
		t.Fatalf("answer = %v, want status_code 201 and body.id ord_9", got)
	}
}

// TestWriteAnswerKeepsATextReplyShort: a text reply is passed on as text,
// cut at the limit so a large page cannot bloat every message after it.
func TestWriteAnswerKeepsATextReplyShort(t *testing.T) {
	got := answerFrom(t, "text/plain", strings.Repeat("x", 3*maxAnswerBody))
	if s, _ := got["body"].(string); len(s) != maxAnswerBody {
		t.Fatalf("body is %d bytes, want it cut to %d", len(s), maxAnswerBody)
	}
}

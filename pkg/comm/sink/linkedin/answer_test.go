// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package linkedin

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gsoultan/hermod/pkg/comm/message"
)

// TestWriteAnswerReportsThePostID: the answer carries the id the platform
// gave the post, read from its reply.
func TestWriteAnswerReportsThePostID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"urn:li:share:7"}`))
	}))
	t.Cleanup(srv.Close)
	sink := NewLinkedInSink("token", "urn:li:person:1", nil)
	sink.SetBaseURL(srv.URL)

	msg := message.AcquireMessage()
	t.Cleanup(func() { message.ReleaseMessage(msg) })
	msg.SetPayload([]byte("hello"))
	

	got, err := sink.WriteAnswer(t.Context(), msg)
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	if got["post_id"] != "urn:li:share:7" {
		t.Fatalf("answer = %v, want post_id urn:li:share:7", got)
	}
}

// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package pinecone

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/message"
)

// TestWriteAnswerReportsTheUpsert: the answer names the vector written and
// the count Pinecone says it upserted.
func TestWriteAnswerReportsTheUpsert(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"upsertedCount":1}`))
	}))
	t.Cleanup(srv.Close)
	sink := NewSink(Config{IndexName: "i", Environment: "e"})
	sink.SetBaseURL(srv.URL)

	msg := message.AcquireMessage()
	t.Cleanup(func() { message.ReleaseMessage(msg) })
	msg.SetID("vec-1")
	msg.SetData("values", []any{0.1, 0.2})

	got, err := sink.WriteAnswer(t.Context(), msg)
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	if got["id"] != "vec-1" || got["upserted"] != int64(1) {
		t.Fatalf("answer = %v, want id vec-1 and upserted 1", got)
	}
}

var _ hermod.AnsweringSink = (*Sink)(nil)

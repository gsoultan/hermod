// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package dynamics365

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gsoultan/hermod/pkg/comm/message"
)

// TestWriteAnswerReportsTheEntityID: Dataverse answers a create with 204 and
// the new record's URL in OData-EntityId; the answer carries its id.
func TestWriteAnswerReportsTheEntityID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("OData-EntityId", "https://org.crm.dynamics.com/api/data/v9.2/accounts(00000000-0000-0000-0000-000000000001)")
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(srv.Close)
	sink := NewSink(Config{Resource: srv.URL, Entity: "accounts", Operation: "create"}, nil)
	sink.token, sink.expiry = "token", time.Now().Add(time.Hour)

	msg := message.AcquireMessage()
	t.Cleanup(func() { message.ReleaseMessage(msg) })
	msg.SetData("name", "Acme")

	got, err := sink.WriteAnswer(t.Context(), msg)
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	if got["id"] != "00000000-0000-0000-0000-000000000001" || got["status_code"] != 204 {
		t.Fatalf("answer = %v, want the entity id and status_code 204", got)
	}
}

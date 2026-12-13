// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package salesforce

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gsoultan/hermod/pkg/comm/message"
)

// TestWriteAnswerReportsTheCreatedRecord: a create answers with the id
// Salesforce assigned and whether it created the record.
func TestWriteAnswerReportsTheCreatedRecord(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"001xx000003DGb2AAG","success":true,"errors":[]}`))
	}))
	t.Cleanup(srv.Close)
	sink := NewSalesforceSink("", "", "", "", "", "Account", "create", "")
	sink.instanceURL, sink.accessToken = srv.URL, "token"

	msg := message.AcquireMessage()
	t.Cleanup(func() { message.ReleaseMessage(msg) })
	msg.SetData("Name", "Acme")

	got, err := sink.WriteAnswer(t.Context(), msg)
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	if got["id"] != "001xx000003DGb2AAG" || got["created"] != true || got["status_code"] != 201 {
		t.Fatalf("answer = %v, want the id, created and status_code 201", got)
	}
}

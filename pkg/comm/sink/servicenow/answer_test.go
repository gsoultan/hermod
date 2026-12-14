// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package servicenow

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gsoultan/hermod/pkg/comm/message"
)

// TestWriteAnswerReportsTheRecordNumber: the answer names the record
// ServiceNow created, its sys_id and its number.
func TestWriteAnswerReportsTheRecordNumber(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"result":{"sys_id":"9d385017","number":"INC0010001","state":"1"}}`))
	}))
	t.Cleanup(srv.Close)
	sink := NewSink(Config{InstanceURL: srv.URL, Table: "incident"})

	msg := message.AcquireMessage()
	t.Cleanup(func() { message.ReleaseMessage(msg) })
	msg.SetData("short_description", "disk full")

	got, err := sink.WriteAnswer(t.Context(), msg)
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	if got["sys_id"] != "9d385017" || got["number"] != "INC0010001" {
		t.Fatalf("answer = %v, want sys_id and number", got)
	}
}

// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package googlesheets

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gsoultan/hermod/pkg/comm/message"
	"google.golang.org/api/option"
	"google.golang.org/api/sheets/v4"
)

// TestWriteAnswerReportsTheAppendedRange: an append answers with the range
// Sheets wrote, so the next step can link to the row.
func TestWriteAnswerReportsTheAppendedRange(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(r.URL.Path, ":append") {
			_, _ = w.Write([]byte(`{"updates":{"updatedRange":"Orders!A5:C5","updatedRows":1}}`))
			return
		}
		_, _ = w.Write([]byte(`{"sheets":[{"properties":{"sheetId":0,"title":"Orders"}}]}`))
	}))
	t.Cleanup(srv.Close)
	svc, err := sheets.NewService(t.Context(), option.WithEndpoint(srv.URL), option.WithoutAuthentication())
	if err != nil {
		t.Fatalf("service: %v", err)
	}
	sink := NewGoogleSheetsSink("sheet-1", "Orders!A1", "append_row", "", "", "")
	sink.svc = svc

	msg := message.AcquireMessage()
	t.Cleanup(func() { message.ReleaseMessage(msg) })
	msg.SetData("total", 12)

	got, err := sink.WriteAnswer(t.Context(), msg)
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	if got["updated_range"] != "Orders!A5:C5" || got["updated_rows"] != int64(1) {
		t.Fatalf("answer = %v, want updated_range and updated_rows", got)
	}
}

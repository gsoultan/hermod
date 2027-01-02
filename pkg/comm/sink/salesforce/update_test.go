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
	"encoding/csv"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/message"
)

// Salesforce refuses an update whose body names the record's own id: "The Id
// field should not be specified in the sobject data." The id belongs in the
// URL only, as does an upsert's external id.
func TestUpdateSendsTheIDInTheURLOnly(t *testing.T) {
	cases := map[string]struct {
		operation, externalID, wantPath, notInBody string
	}{
		"update": {"update", "", "/sobjects/Lead/00Q1", "Id"},
		"upsert": {"upsert", "Ext__c", "/sobjects/Lead/Ext__c/e-7", "Ext__c"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			var path string
			var body map[string]any
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				path = r.Method + " " + r.URL.Path
				_ = json.NewDecoder(r.Body).Decode(&body)
				w.WriteHeader(http.StatusNoContent)
			}))
			t.Cleanup(srv.Close)
			sink := NewSalesforceSink("", "", "", "", "", "Lead", c.operation, c.externalID)
			sink.instanceURL, sink.accessToken = srv.URL, "token"

			msg := message.AcquireMessage()
			t.Cleanup(func() { message.ReleaseMessage(msg) })
			msg.SetData("Id", "00Q1")
			msg.SetData("Ext__c", "e-7")
			msg.SetData("Rating", "Hot")
			if err := sink.Write(t.Context(), msg); err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(path, "PATCH ") || !strings.HasSuffix(path, c.wantPath) {
				t.Errorf("request = %s, want PATCH ...%s", path, c.wantPath)
			}
			if _, sent := body[c.notInBody]; sent || body["Rating"] != "Hot" {
				t.Errorf("body = %v, want Rating without %s", body, c.notInBody)
			}
			if msg.Data()["Id"] != "00Q1" {
				t.Error("the message lost its id")
			}
		})
	}
}

// A batch is uploaded as CSV. Text with a quote or a line break, which is what
// a model writes, used to break the row and every one after it.
func TestBatchQuotesTextInTheCSV(t *testing.T) {
	var rows [][]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			b, _ := io.ReadAll(r.Body)
			var err error
			if rows, err = csv.NewReader(strings.NewReader(string(b))).ReadAll(); err != nil {
				t.Errorf("not CSV: %v\n%s", err, b)
			}
		}
		_, _ = w.Write([]byte(`{"id":"job"}`))
	}))
	t.Cleanup(srv.Close)
	sink := NewSalesforceSink("", "", "", "", "", "Lead", "update", "")
	sink.instanceURL, sink.accessToken = srv.URL, "token"

	text := "Makes \"smart\" locks,\nin Jakarta"
	var msgs []hermod.Message
	for _, id := range []string{"00Q1", "00Q2"} {
		msg := message.AcquireMessage()
		t.Cleanup(func() { message.ReleaseMessage(msg) })
		msg.SetData("Id", id)
		msg.SetData("Description", text)
		if id == "00Q1" {
			msg.SetData("Phone", nil)
		}
		msgs = append(msgs, msg)
	}
	if err := sink.WriteBatch(t.Context(), msgs); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || strings.Join(rows[0], ",") != "Description,Id,Phone" {
		t.Fatalf("rows = %q", rows)
	}
	for i, id := range []string{"00Q1", "00Q2"} {
		if rows[i+1][0] != text || rows[i+1][1] != id || rows[i+1][2] != "" {
			t.Errorf("row %d = %q", i+1, rows[i+1])
		}
	}
}

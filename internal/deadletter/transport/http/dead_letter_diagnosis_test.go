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
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/storage"
)

// A dead letter whose failure was diagnosed carries the diagnosis laid out, so
// the page shows the headline in the list and what to do when it is opened,
// instead of the error's one long sentence. The raw JSON stays out of the
// metadata the page lists.
func TestADiagnosedDeadLetterCarriesItsDiagnosis(t *testing.T) {
	st := newStore()
	st.letters["dl-slow"] = storage.DeadLetter{ID: "dl-slow", VHost: "a", WorkflowID: "wf-a", MessageID: "m-1",
		NodeID: "lookup", Error: "db_lookup: the time went on the lookup's own query", FailedAt: time.Now(),
		Status: storage.DeadLetterQueued, Metadata: map[string]string{"table": "orders",
			hermod.DiagnosisMetadataKey: `{"kind":"slow_query","headline":"The lookup's own query was too slow"}`}}

	for _, path := range []string{"/api/dead-letters", "/api/dead-letters/dl-slow"} {
		rec := serve(st, viewerA, http.MethodGet, path, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
		type item struct {
			ID        string            `json:"id"`
			Diagnosis *hermod.Diagnosis `json:"diagnosis"`
			Metadata  map[string]string `json:"metadata"`
		}
		var items []item
		if path == "/api/dead-letters" {
			var body struct {
				Data []item `json:"data"`
			}
			if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			for _, d := range body.Data {
				if d.ID == "dl-slow" {
					items = append(items, d)
				}
			}
		} else {
			var one item
			if err := json.NewDecoder(rec.Body).Decode(&one); err != nil {
				t.Fatal(err)
			}
			items = []item{one}
		}
		if len(items) != 1 {
			t.Fatalf("%s: %d rows, want 1", path, len(items))
		}
		got := items[0]
		if got.Diagnosis == nil || got.Diagnosis.Headline != "The lookup's own query was too slow" {
			t.Errorf("%s: diagnosis = %+v", path, got.Diagnosis)
		}
		if _, ok := got.Metadata[hermod.DiagnosisMetadataKey]; ok || got.Metadata["table"] != "orders" {
			t.Errorf("%s: metadata = %v, want the user's keys without the diagnosis JSON", path, got.Metadata)
		}
	}
}

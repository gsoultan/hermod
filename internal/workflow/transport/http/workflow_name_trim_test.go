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
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gsoultan/hermod/internal/api/handlers"
	"github.com/gsoultan/hermod/internal/engine/registry"
	"github.com/gsoultan/hermod/internal/storage"
)

// A workflow's name is saved without the spaces around it. A name typed or
// pasted as "Class To Catalog " looked the same in every list but did not match
// a search, a filter or a query by name, and a name of only spaces was accepted
// as one.
func TestAWorkflowNameIsSavedWithoutSurroundingSpaces(t *testing.T) {
	store := newSQLiteStore(t, "workflow-name-trim")
	h := &WorkflowHandler{Handler: &handlers.Handler{Storage: store, LogStorage: store, Registry: registry.NewRegistry(store)}}
	mux := http.NewServeMux()
	h.RegisterWorkflowRoutes(mux)
	if err := store.CreateSource(t.Context(), storage.Source{ID: "in", Name: "signups", Type: "webhook", Config: map[string]string{"path": "/api/webhooks/signups"}}); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateSink(t.Context(), storage.Sink{ID: "out", Name: "audit-log", Type: "stdout"}); err != nil {
		t.Fatal(err)
	}
	flow := func(name string) *strings.Reader {
		body, _ := json.Marshal(map[string]any{
			"name":  name,
			"nodes": []map[string]any{{"id": "s", "type": "source", "ref_id": "in"}, {"id": "k", "type": "sink", "ref_id": "out"}},
			"edges": []map[string]any{{"id": "e", "source_id": "s", "target_id": "k"}},
		})
		return strings.NewReader(string(body))
	}
	storedName := func(id string) string {
		t.Helper()
		wf, err := store.GetWorkflow(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		return wf.Name
	}

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/workflows", flow("  Class To Catalog \t")))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status %d: %s", rec.Code, rec.Body)
	}
	var created struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.ID == "" {
		t.Fatalf("no id in %s (%v)", rec.Body, err)
	}
	if got := storedName(created.ID); got != "Class To Catalog" {
		t.Errorf("created name stored as %q, want %q", got, "Class To Catalog")
	}
	if created.Name != "Class To Catalog" {
		t.Errorf("create answered with name %q, want %q", created.Name, "Class To Catalog")
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPut, "/api/workflows/"+created.ID, flow(" Class To Catalog Sync  ")))
	if rec.Code != http.StatusOK {
		t.Fatalf("update status %d: %s", rec.Code, rec.Body)
	}
	if got := storedName(created.ID); got != "Class To Catalog Sync" {
		t.Errorf("updated name stored as %q, want %q", got, "Class To Catalog Sync")
	}

	for _, method := range []string{http.MethodPost, http.MethodPut} {
		path := "/api/workflows"
		if method == http.MethodPut {
			path += "/" + created.ID
		}
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), method, path, flow("   ")))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s with a name of only spaces: status %d, want 400: %s", method, rec.Code, rec.Body)
		}
	}
}

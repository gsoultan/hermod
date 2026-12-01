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
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gsoultan/hermod/internal/api/handlers"
	"github.com/gsoultan/hermod/internal/storage"
)

// TestMain makes the install look set up, so the role guards apply rather
// than the first-run bypass.
func TestMain(m *testing.M) {
	_ = os.Setenv("HERMOD_DB_TYPE", "sqlite")
	_ = os.Setenv("HERMOD_DB_CONN", "file::memory:")
	os.Exit(m.Run())
}

type store struct {
	storage.Storage
	rows   map[string]storage.WorkflowError
	filter storage.WorkflowErrorFilter
	fixed  map[string]string
}

func newStore() *store {
	t0 := time.Date(2026, 12, 1, 9, 41, 0, 0, time.UTC)
	return &store{fixed: map[string]string{}, rows: map[string]storage.WorkflowError{
		"e-a": {ID: "e-a", VHost: "a", WorkflowID: "wf-a", NodeID: "find-customer", Kind: storage.WorkflowErrorMessages,
			Headline: "The lookup's own query was too slow", Count: 212, FirstFailedAt: t0, LastFailedAt: t0,
			Diagnosis: `{"kind":"slow_query","headline":"The lookup's own query was too slow"}`},
		"e-b": {ID: "e-b", VHost: "b", WorkflowID: "wf-b", SinkID: "snk", Kind: storage.WorkflowErrorMessages, Count: 1, LastFailedAt: t0},
	}}
}

func (s *store) GetWorkflow(_ context.Context, id string) (storage.Workflow, error) {
	if id != "wf-a" {
		return storage.Workflow{}, storage.ErrNotFound
	}
	return storage.Workflow{ID: "wf-a", Name: "Invoice sync", Active: true, Status: "running", Nodes: []storage.WorkflowNode{
		{ID: "find-customer", Type: "transformer", Config: map[string]any{"label": "Find customer"}},
	}}, nil
}
func (s *store) ListUsers(context.Context, storage.CommonFilter) ([]storage.User, int, error) {
	return []storage.User{{Username: "root"}}, 1, nil
}
func (s *store) AddWorkflowErrors(context.Context, []storage.WorkflowError) error { return nil }
func (s *store) GetWorkflowError(_ context.Context, id string) (storage.WorkflowError, error) {
	e, ok := s.rows[id]
	if !ok {
		return e, storage.ErrNotFound
	}
	return e, nil
}
func (s *store) ListWorkflowErrors(_ context.Context, f storage.WorkflowErrorFilter) ([]storage.WorkflowError, error) {
	s.filter = f
	var out []storage.WorkflowError
	for _, e := range s.rows {
		if f.VHosts == nil || strings.Contains(strings.Join(f.VHosts, ","), e.VHost) {
			out = append(out, e)
		}
	}
	return out, nil
}
func (s *store) FixWorkflowError(_ context.Context, id, by string, _ time.Time) error {
	s.fixed[id] = by
	return nil
}
func (s *store) PurgeWorkflowErrors(context.Context, time.Time) (int64, error) { return 0, nil }

func serve(st storage.Storage, user *storage.User, method, path string) *httptest.ResponseRecorder {
	h := NewHandler(&handlers.Handler{Storage: st, LogStorage: st})
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	req := httptest.NewRequestWithContext(context.Background(), method, path, nil)
	req = req.WithContext(context.WithValue(req.Context(), handlers.UserContextKey, user))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

var (
	editorA = &storage.User{Username: "ada", Role: storage.RoleEditor, VHosts: []string{"a"}}
	viewerA = &storage.User{Username: "vic", Role: storage.RoleViewer, VHosts: []string{"a"}}
	admin   = &storage.User{Username: "root", Role: storage.RoleAdministrator}
)

func TestTheListIsScopedNamedAndDiagnosed(t *testing.T) {
	st := newStore()
	rec := serve(st, viewerA, http.MethodGet, "/api/workflow-errors?days=3")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if len(st.filter.VHosts) != 1 || st.filter.VHosts[0] != "a" || !st.filter.Open || st.filter.Since.IsZero() {
		t.Fatalf("filter %+v", st.filter)
	}
	var body struct {
		Data []struct {
			ID           string `json:"id"`
			WorkflowName string `json:"workflow_name"`
			StepName     string `json:"step_name"`
			Diagnosis    *struct {
				Kind string `json:"kind"`
			} `json:"diagnosis"`
			WorkflowActive bool `json:"workflow_active"`
		} `json:"data"`
		Open int `json:"open"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body.Open != 1 || len(body.Data) != 1 {
		t.Fatalf("body %s", rec.Body.String())
	}
	d := body.Data[0]
	if d.ID != "e-a" || d.WorkflowName != "Invoice sync" || d.StepName != "Find customer" || d.Diagnosis == nil || d.Diagnosis.Kind != "slow_query" || !d.WorkflowActive {
		t.Fatalf("row %+v / %s", d, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"workflow_name"`) || !strings.Contains(rec.Body.String(), `"step_name"`) {
		t.Fatalf("snake_case names missing: %s", rec.Body.String())
	}

	serve(st, admin, http.MethodGet, "/api/workflow-errors?status=all")
	if st.filter.VHosts != nil || st.filter.Open {
		t.Fatalf("admin, all: filter %+v", st.filter)
	}
	if rec := serve(st, viewerA, http.MethodGet, "/api/workflow-errors?vhost=b"); rec.Code != http.StatusForbidden {
		t.Fatalf("another vhost: status %d", rec.Code)
	}
	if rec := serve(st, viewerA, http.MethodGet, "/api/workflow-errors?days=99"); rec.Code != http.StatusBadRequest {
		t.Fatalf("days=99: status %d", rec.Code)
	}
}

func TestMarkingFixedNeedsAnEditorOfThatVHost(t *testing.T) {
	st := newStore()
	if rec := serve(st, viewerA, http.MethodPost, "/api/workflow-errors/e-a/fix"); rec.Code != http.StatusForbidden {
		t.Fatalf("viewer: status %d", rec.Code)
	}
	if rec := serve(st, editorA, http.MethodPost, "/api/workflow-errors/e-b/fix"); rec.Code != http.StatusNotFound {
		t.Fatalf("another vhost's: status %d, want 404", rec.Code)
	}
	if rec := serve(st, editorA, http.MethodPost, "/api/workflow-errors/e-a/fix"); rec.Code != http.StatusOK || st.fixed["e-a"] != "ada" {
		t.Fatalf("editor: status %d, fixed %v", rec.Code, st.fixed)
	}
}

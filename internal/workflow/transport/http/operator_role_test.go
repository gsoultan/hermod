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
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gsoultan/hermod/internal/api/handlers"
	"github.com/gsoultan/hermod/internal/engine/registry"
	"github.com/gsoultan/hermod/internal/storage"
)

// operatorStore is a configured system with users, so RbacMiddleware enforces
// roles rather than taking the first-run bypass that lets every request through.
type operatorStore struct {
	*vhostScopeStorage
}

func (operatorStore) ListUsers(context.Context, storage.CommonFilter) ([]storage.User, int, error) {
	return nil, 1, nil
}

// operatorMux serves the workflow routes over store, on a system that has
// finished its first run.
func operatorMux(t *testing.T, store *vhostScopeStorage) *http.ServeMux {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "db_config.yaml"),
		[]byte("type: sqlite\nconn: \"file::memory:\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HERMOD_CONFIG_DIR", dir)
	wrapped := operatorStore{store}
	mux := http.NewServeMux()
	NewWorkflowHandler(&handlers.Handler{Storage: wrapped, LogStorage: wrapped, Registry: &registry.Registry{}}).RegisterWorkflowRoutes(mux)
	return mux
}

// An Operator is a Viewer who may also turn flows on and off. Turning one off
// is the case to prove: it needs no engine, so the request reaches storage and
// the saved flow shows whether the Operator was let through.
func TestOperatorTurnsAFlowOnAndOff(t *testing.T) {
	for _, target := range []string{
		"/api/workflows/wf-ops/toggle",
		"/api/workflows/batch/toggle",
	} {
		t.Run(target, func(t *testing.T) {
			store := &vhostScopeStorage{mockWorkspaceStorage: newMockWorkspaceStorage()}
			store.workflows["wf-ops"] = storage.Workflow{ID: "wf-ops", Name: "Ops sync", VHost: "ops", Active: true, Status: "Active"}
			mux := operatorMux(t, store)

			operator := &storage.User{ID: "u-op", Role: storage.RoleOperator, VHosts: []string{"ops"}}
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, target,
				strings.NewReader(`{"ids":["wf-ops"],"active":false}`))
			req = req.WithContext(context.WithValue(req.Context(), handlers.UserContextKey, operator))
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("an Operator turning a flow off was answered %d, want 200: %s", rec.Code, rec.Body.String())
			}
			saved, err := store.GetWorkflow(t.Context(), "wf-ops")
			if err != nil {
				t.Fatal(err)
			}
			if saved.Active {
				t.Error("an Operator turned a flow off and it is still on")
			}
		})
	}
}

// Everything else that changes a flow stays an Editor's. An Operator in the
// flow's own vhost is refused, so the refusal is the role and not the vhost.
func TestOperatorCannotChangeAFlow(t *testing.T) {
	const wf = `{"id":"wf-sales","name":"Sales orders","vhost":"sales","nodes":[],"edges":[]}`
	for _, tc := range []struct{ method, target, body string }{
		{http.MethodPost, "/api/workflows", wf},
		{http.MethodPut, "/api/workflows/wf-sales", wf},
		{http.MethodDelete, "/api/workflows/wf-sales", ""},
		{http.MethodPost, "/api/workflows/wf-sales/drain", ""},
		{http.MethodPost, "/api/workflows/wf-sales/changes-missing/resolve", `{"choice":"continue"}`},
		{http.MethodPost, "/api/workflows/wf-sales/rebuild", `{}`},
		{http.MethodPost, "/api/workflows/wf-sales/rollback/1", ""},
		{http.MethodPost, "/api/workflows/import", wf},
		{http.MethodGet, "/api/workflows/wf-sales/export", ""},
		{http.MethodPost, "/api/workflows/batch/delete", `{"ids":["wf-sales"]}`},
		{http.MethodPost, "/api/workflows/batch/workspace", `{"ids":["wf-sales"],"workspace_id":""}`},
	} {
		t.Run(tc.method+" "+tc.target, func(t *testing.T) {
			store := &vhostScopeStorage{mockWorkspaceStorage: newMockWorkspaceStorage()}
			store.workflows["wf-sales"] = storage.Workflow{ID: "wf-sales", Name: "Sales orders", VHost: "sales"}
			mux := operatorMux(t, store)
			operator := &storage.User{ID: "u-op", Role: storage.RoleOperator, VHosts: []string{"sales"}}

			code, body := vhostScopeCall(t, mux, operator, tc.method, tc.target, tc.body)
			if code != http.StatusForbidden {
				t.Errorf("an Operator was answered %d, want 403: %.200s", code, body)
			}
			if len(store.writes) != 0 {
				t.Errorf("an Operator wrote to a flow: %v", store.writes)
			}
		})
	}
}

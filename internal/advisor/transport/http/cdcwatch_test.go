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
	"strings"
	"testing"

	"github.com/gsoultan/hermod/internal/advisor/cdcwatch"
	"github.com/gsoultan/hermod/internal/api/handlers"
	"github.com/gsoultan/hermod/internal/storage"
)

type cdcRig struct {
	mux     *http.ServeMux
	store   storage.Storage
	checked int
}

func newCDCRig(t *testing.T) *cdcRig {
	t.Helper()
	r := &cdcRig{store: storeWith(t)}
	for _, src := range []storage.Source{
		{ID: "a", Name: "orders-db", Type: "postgres", VHost: "team-a", Config: map[string]string{"connection_string": "postgres://u:secret@db:5432/orders"}},
		{ID: "b", Name: "billing", Type: "postgres", VHost: "team-b", Config: map[string]string{"connection_string": "postgres://u:secret@db:5432/billing"}},
		{ID: "k", Name: "events", Type: "kafka", VHost: "team-a"},
	} {
		if err := r.store.CreateSource(t.Context(), src); err != nil {
			t.Fatal(err)
		}
	}
	w := cdcwatch.NewWatcher(cdcwatch.Deps{
		Store: func() cdcwatch.Store { return r.store },
		Locate: func(_ context.Context, src storage.Source) (string, string, error) {
			return "pgx", src.Config["connection_string"], nil
		},
		Check: func(context.Context, string, string, cdcwatch.Input) (cdcwatch.Report, error) {
			r.checked++
			return cdcwatch.Report{Engine: cdcwatch.EnginePostgres, Holders: []cdcwatch.Holder{{Name: "debezium_orders", Status: cdcwatch.StatusErr, Alert: true}}}, nil
		},
	})
	h := NewCDCWatchHandler(&handlers.Handler{Storage: r.store, LogStorage: r.store}, w)
	r.mux = http.NewServeMux()
	h.RegisterCDCWatchRoutes(r.mux)
	return r
}

func (r *cdcRig) do(t *testing.T, method, path, body string, role storage.Role, vhosts ...string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	req = req.WithContext(context.WithValue(req.Context(), handlers.UserContextKey,
		&storage.User{ID: "u", Username: "tester", Role: role, VHosts: vhosts}))
	rec := httptest.NewRecorder()
	r.mux.ServeHTTP(rec, req)
	return rec
}

// Home asks for the latest check of every database the person may see;
// it names only their sources, and never a credential.
func TestCDCWatchListsWhatTheCallerMaySee(t *testing.T) {
	r := newCDCRig(t)
	if rec := r.do(t, http.MethodPost, "/api/sources/a/cdc-check", "", storage.RoleEditor, "team-a"); rec.Code != http.StatusOK {
		t.Fatalf("check: %d %s", rec.Code, rec.Body)
	}
	if rec := r.do(t, http.MethodPost, "/api/sources/b/cdc-check", "", storage.RoleAdministrator); rec.Code != http.StatusOK {
		t.Fatalf("check: %d %s", rec.Code, rec.Body)
	}
	rec := r.do(t, http.MethodGet, "/api/cdc-watch", "", storage.RoleViewer, "team-a")
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "secret") {
		t.Fatalf("a credential reached the response: %s", rec.Body)
	}
	var got []cdcwatch.Entry
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Sources[0].ID != "a" {
		t.Fatalf("team-a sees %+v", got)
	}
}

func TestCDCCheckIsForEditorsOfTheSourcesVHost(t *testing.T) {
	r := newCDCRig(t)
	for _, tc := range []struct {
		name   string
		role   storage.Role
		vhosts []string
		path   string
		want   int
	}{
		{"viewer", storage.RoleViewer, []string{"team-a"}, "/api/sources/a/cdc-check", http.StatusForbidden},
		{"other vhost", storage.RoleEditor, []string{"team-b"}, "/api/sources/a/cdc-check", http.StatusForbidden},
		{"missing", storage.RoleEditor, []string{"team-a"}, "/api/sources/nope/cdc-check", http.StatusNotFound},
		{"not a database with CDC", storage.RoleEditor, []string{"team-a"}, "/api/sources/k/cdc-check", http.StatusUnprocessableEntity},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if rec := r.do(t, http.MethodPost, tc.path, "", tc.role, tc.vhosts...); rec.Code != tc.want {
				t.Fatalf("got %d, want %d: %s", rec.Code, tc.want, rec.Body)
			}
		})
	}
	if r.checked != 0 {
		t.Fatal("a database was checked for a caller who may not")
	}
}

func TestCDCWatchSettingsAreForAdministrators(t *testing.T) {
	r := newCDCRig(t)
	if rec := r.do(t, http.MethodPut, "/api/cdc-watch/settings", `{"off":true}`, storage.RoleEditor); rec.Code != http.StatusForbidden {
		t.Fatalf("editor saved settings: %d", rec.Code)
	}
	if rec := r.do(t, http.MethodPut, "/api/cdc-watch/settings", `{"stale_minutes":30,"warn_gb":5,"interval_minutes":0}`, storage.RoleAdministrator); rec.Code != http.StatusNoContent {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	rec := r.do(t, http.MethodGet, "/api/cdc-watch/settings", "", storage.RoleAdministrator)
	var s cdcwatch.Settings
	if err := json.NewDecoder(rec.Body).Decode(&s); err != nil {
		t.Fatal(err)
	}
	if s.StaleMinutes != 30 || s.WarnGB != 5 || s.IntervalMinutes != 5 {
		t.Fatalf("read back %+v (zero interval shows the default)", s)
	}
	if rec := r.do(t, http.MethodPut, "/api/cdc-watch/settings", `{"warn_gb":-3}`, storage.RoleAdministrator); rec.Code != http.StatusBadRequest {
		t.Fatalf("negative size accepted: %d", rec.Code)
	}
}

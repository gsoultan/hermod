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
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gsoultan/hermod/internal/advisor/preflight"
	"github.com/gsoultan/hermod/internal/api/handlers"
	"github.com/gsoultan/hermod/internal/storage"
)

func preflightMux(t *testing.T, run func(context.Context, storage.Source) (preflight.Report, error)) *http.ServeMux {
	t.Helper()
	h := NewPreflightHandler(&handlers.Handler{Storage: storeWith(t)})
	h.run = run
	mux := http.NewServeMux()
	h.RegisterPreflightRoutes(mux)
	return mux
}

func postPreflight(t *testing.T, mux *http.ServeMux, body string, role storage.Role, vhosts ...string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/sources/preflight", strings.NewReader(body))
	req = req.WithContext(context.WithValue(req.Context(), handlers.UserContextKey,
		&storage.User{ID: "u-1", Username: "tester", Role: role, VHosts: vhosts}))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

const pgSource = `{"type":"postgres","vhost":"team-a","config":{"host":"db","tables":"public.orders"}}`

func TestPreflightReturnsTheChecks(t *testing.T) {
	var got storage.Source
	mux := preflightMux(t, func(_ context.Context, src storage.Source) (preflight.Report, error) {
		got = src
		return preflight.Report{Engine: "postgres", Checks: []preflight.Check{{Status: preflight.Err, Title: "wal_level is replica"}}}, nil
	})
	rec := postPreflight(t, mux, pgSource, storage.RoleEditor, "team-a")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var body struct {
		Engine   string            `json:"engine"`
		Blocking bool              `json:"blocking"`
		Checks   []preflight.Check `json:"checks"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if !body.Blocking || len(body.Checks) != 1 || got.Type != "postgres" || got.Config["tables"] != "public.orders" {
		t.Errorf("body = %+v, source = %+v", body, got)
	}
}

func TestPreflightAnswers(t *testing.T) {
	for _, tc := range []struct {
		name   string
		body   string
		role   storage.Role
		vhosts []string
		err    error
		want   int
	}{
		{"a viewer", pgSource, storage.RoleViewer, []string{"team-a"}, nil, http.StatusForbidden},
		{"another vhost's editor", pgSource, storage.RoleEditor, []string{"team-b"}, nil, http.StatusForbidden},
		{"change capture off", `{"type":"postgres","vhost":"team-a","config":{"use_cdc":"false"}}`, storage.RoleEditor, []string{"team-a"}, nil, http.StatusNoContent},
		{"a type with no checks", pgSource, storage.RoleEditor, []string{"team-a"}, preflight.ErrUnsupported, http.StatusUnprocessableEntity},
		// The database named in the form not answering is the form's problem,
		// as it is for Test Connection, not Hermod's: a 502 here read as a
		// server fault, to monitoring and to the E2E suite, on every Test of
		// an unreachable host.
		{"a database that does not answer", pgSource, storage.RoleEditor, []string{"team-a"}, errors.New("dial tcp: refused"), http.StatusBadRequest},
		{"a bad body", `{`, storage.RoleEditor, []string{"team-a"}, nil, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mux := preflightMux(t, func(context.Context, storage.Source) (preflight.Report, error) {
				return preflight.Report{}, tc.err
			})
			if rec := postPreflight(t, mux, tc.body, tc.role, tc.vhosts...); rec.Code != tc.want {
				t.Errorf("status %d, want %d: %s", rec.Code, tc.want, rec.Body)
			}
		})
	}
}

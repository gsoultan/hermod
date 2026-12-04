// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package handlers_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gsoultan/hermod/internal/api/handlers"
	deadletterhttp "github.com/gsoultan/hermod/internal/deadletter/transport/http"
	executionshttp "github.com/gsoultan/hermod/internal/executions/transport/http"
	"github.com/gsoultan/hermod/internal/storage"
	workflowhttp "github.com/gsoultan/hermod/internal/workflow/transport/http"
)

// usersExist is a configured system with users, so RbacMiddleware enforces
// roles instead of taking the first-run bypass. Anything past the guard
// reaches the nil Storage and panics, which the caller reads as "let through".
type usersExist struct{ storage.Storage }

func (usersExist) ListUsers(context.Context, storage.CommonFilter) ([]storage.User, int, error) {
	return nil, 1, nil
}

func operatorRoutesMux(t *testing.T) *http.ServeMux {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "db_config.yaml"),
		[]byte("type: sqlite\nconn: \"file::memory:\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HERMOD_CONFIG_DIR", dir)
	h := &handlers.Handler{Storage: usersExist{}}
	mux := http.NewServeMux()
	deadletterhttp.NewHandler(h).RegisterRoutes(mux)
	executionshttp.NewExecutionsHandler(h).RegisterExecutionRoutes(mux)
	workflowhttp.NewWorkflowHandler(h).RegisterWorkflowRoutes(mux)
	return mux
}

// forbidden reports whether the guard refused role on the route. A handler
// that ran past it and panicked on the empty store was let through.
func forbidden(t *testing.T, mux *http.ServeMux, role storage.Role, method, target, body string) (refused bool) {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, target, strings.NewReader(body))
	req = req.WithContext(context.WithValue(req.Context(), handlers.UserContextKey,
		&storage.User{ID: "u", Role: role}))
	rec := httptest.NewRecorder()
	defer func() {
		if recover() != nil {
			refused = false
		}
	}()
	mux.ServeHTTP(rec, req)
	return rec.Code == http.StatusForbidden && strings.Contains(rec.Body.String(), "Forbidden")
}

// An Operator runs flows without changing them: besides turning them on and
// off, it replays a run, a dead letter, a dead letter it edited first (Test
// and replay checks it on the way), a batch of dead letters, and every dead
// letter of one flow. A Viewer does none of that.
func TestOperatorMayReplay(t *testing.T) {
	for _, tc := range []struct{ method, target, body string }{
		{http.MethodPost, "/api/dead-letters/dl-1/replay", `{}`},
		{http.MethodPost, "/api/dead-letters/dl-1/check", `{}`},
		{http.MethodPost, "/api/dead-letters/replay", `{"ids":["dl-1"]}`},
		{http.MethodPost, "/api/workflows/wf-1/executions/run-1/replay", `{}`},
		{http.MethodPost, "/api/workflows/wf-1/drain", ``},
	} {
		t.Run(tc.target, func(t *testing.T) {
			mux := operatorRoutesMux(t)
			if forbidden(t, mux, storage.RoleOperator, tc.method, tc.target, tc.body) {
				t.Error("an Operator was refused a replay")
			}
			if !forbidden(t, mux, storage.RoleViewer, tc.method, tc.target, tc.body) {
				t.Error("a Viewer was let through a replay")
			}
		})
	}
}

// Replaying is running; discarding a dead letter or starting a run with input
// an Operator typed is not, and stays an Editor's.
func TestOperatorMayNotDiscardOrRunWithInput(t *testing.T) {
	for _, tc := range []struct{ method, target, body string }{
		{http.MethodPost, "/api/dead-letters/discard", `{"ids":["dl-1"]}`},
		{http.MethodPost, "/api/workflows/wf-1/run", `{}`},
	} {
		t.Run(tc.target, func(t *testing.T) {
			if !forbidden(t, operatorRoutesMux(t), storage.RoleOperator, tc.method, tc.target, tc.body) {
				t.Error("an Operator was let through")
			}
		})
	}
}

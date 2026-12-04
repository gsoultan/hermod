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
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gsoultan/hermod/internal/storage"
)

// An administrator can make a user an Operator: someone who reads what a
// Viewer reads and may also turn workflows on and off.
func TestUserCanBeMadeAnOperator(t *testing.T) {
	h, store := newAdminHandler(storage.User{ID: "u1", Username: "alice", Role: storage.RoleViewer})

	rec := httptest.NewRecorder()
	h.UpdateUser(rec, adminRequest(t, http.MethodPut, `{"role":"Operator"}`))

	if rec.Code != http.StatusOK {
		t.Fatalf("update failed: %d — %s", rec.Code, rec.Body.String())
	}
	if store.user.Role != storage.RoleOperator {
		t.Errorf("saved role = %q, want Operator", store.user.Role)
	}
}

// A role the guard does not know is allowed nothing. Saving one, a lower-case
// "operator" for instance, used to succeed, and the guard then let the user
// through every Editor route because it only singled out "Viewer".
func TestUnknownRoleIsRefused(t *testing.T) {
	h, store := newAdminHandler(storage.User{ID: "u1", Username: "alice", Role: storage.RoleViewer})

	rec := httptest.NewRecorder()
	h.UpdateUser(rec, adminRequest(t, http.MethodPut, `{"role":"operator"}`))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("an unknown role was answered %d, want 400: %s", rec.Code, rec.Body.String())
	}
	if store.user.Role != storage.RoleViewer {
		t.Errorf("an unknown role was saved: %q", store.user.Role)
	}
}

// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".


package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A ZKTeco clock in ADMS mode has no session and no way to send one: its
// serial number is its identity, checked against the workflows reading it by
// the receiver (pkg/comm/source/zkteco). The paths are fixed by the clock's
// firmware, outside /api/, and must stay reachable without a session.
func TestClockPushPathsArePublic(t *testing.T) {
	reached := false
	guard := (&Handler{}).AuthMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached = true
		w.WriteHeader(http.StatusOK)
	}))
	for _, tc := range []struct {
		method, path string
		public       bool
	}{
		{http.MethodGet, "/iclock/cdata", true},
		{http.MethodPost, "/iclock/cdata", true},
		{http.MethodGet, "/iclock/getrequest", true},
		{http.MethodPost, "/iclock/devicecmd", true},
		{http.MethodGet, "/iclock/cdata.aspx", true},
		{http.MethodGet, "/api/iclock/cdata", false},
	} {
		reached = false
		rec := httptest.NewRecorder()
		guard.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), tc.method, tc.path, nil))
		if tc.public != reached {
			t.Errorf("%s %s: reached = %v (code %d), want public = %v", tc.method, tc.path, reached, rec.Code, tc.public)
		}
	}
}

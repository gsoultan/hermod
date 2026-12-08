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
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// chunked is a request as a proxy such as Cloudflare Tunnel forwards it: the
// length unknown (-1), whatever the browser sent.
func chunked(t *testing.T, body string) *http.Request {
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", io.NopCloser(strings.NewReader(body)))
	r.ContentLength = -1
	return r
}

// An optional body used to be skipped only when ContentLength was 0. Behind
// Cloudflare Tunnel an empty body arrives with length -1, was decoded, and the
// person was shown the decoder's whole message: "EOF".
func TestDecodeOptionalJSONBodyTakesAnEmptyBodyOfUnknownLength(t *testing.T) {
	h := &Handler{}
	for _, tc := range []struct {
		name, body string
		ok         bool
		want       string
	}{
		{"empty", "", true, ""},
		{"set", `{"reason":"bad batch"}`, true, "bad batch"},
		{"not JSON", `{"reason":`, false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var in struct {
				Reason string `json:"reason"`
			}
			w := httptest.NewRecorder()
			ok := h.DecodeOptionalJSONBody(w, chunked(t, tc.body), 1<<10, &in, "")
			if ok != tc.ok || in.Reason != tc.want {
				t.Fatalf("ok = %v, reason = %q; want %v, %q (%d %s)", ok, in.Reason, tc.ok, tc.want, w.Code, w.Body)
			}
			if !ok && (w.Code != http.StatusBadRequest || strings.Contains(w.Body.String(), `"EOF"`)) {
				t.Fatalf("refusal = %d %s", w.Code, w.Body)
			}
		})
	}
}

// A body that is required and missing says so, not "EOF".
func TestDecodeJSONBodyNamesAMissingBody(t *testing.T) {
	w := httptest.NewRecorder()
	var in struct{}
	if (&Handler{}).DecodeJSONBody(w, chunked(t, ""), 1<<10, &in, "") {
		t.Fatal("an empty body was accepted")
	}
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "no body") {
		t.Fatalf("got %d %s", w.Code, w.Body)
	}
}

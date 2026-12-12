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
)

func previewMux(t *testing.T) *http.ServeMux {
	t.Helper()
	h, _ := handlerFor(map[string]string{"path": "contact"})
	mux := http.NewServeMux()
	h.RegisterFormRoutes(mux)
	return mux
}

func makePreview(t *testing.T, mux *http.ServeMux, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/form-preview", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(rec, r)
	return rec
}

// TestTheBuilderPreviewsTheRealPage: the builder's desktop and phone
// previews show the page the server will draw, from the unsaved form, so
// what is previewed is what is published.
func TestTheBuilderPreviewsTheRealPage(t *testing.T) {
	mux := previewMux(t)
	rec := makePreview(t, mux, `{"fields":[{"name":"n","label":"Your name","type":"text"}],"form_title":"Draft <form>","form_style":{"theme":"dark"}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("answered %d %s", rec.Code, rec.Body.String())
	}
	var got struct{ URL string }
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if !strings.HasPrefix(got.URL, "/forms/_preview/") || len(got.URL) < len("/forms/_preview/")+32 {
		t.Fatalf("preview url %q", got.URL)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, got.URL, nil))
	body := rec.Body.String()
	for _, want := range []string{"Draft &lt;form&gt;", "Your name", "hf-theme-dark", "data-preview"} {
		if !strings.Contains(body, want) {
			t.Errorf("the preview lacks %q", want)
		}
	}
	if strings.Contains(body, "hf_token") {
		t.Error("a preview carries a submission token; it must not be postable")
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/forms/_preview/0123456789abcdef0123456789abcdef", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("an unknown preview answered %d", rec.Code)
	}
}

// TestAPreviewIsBounded: previews live in memory, so each is capped in size
// and the number kept is capped too, oldest dropped first.
func TestAPreviewIsBounded(t *testing.T) {
	mux := previewMux(t)
	if rec := makePreview(t, mux, `{"form_title":"`+strings.Repeat("x", maxPreviewBytes)+`"}`); rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("an oversize preview answered %d", rec.Code)
	}
	if rec := makePreview(t, mux, `{"fields":"not a list"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("a malformed preview answered %d", rec.Code)
	}
	var first string
	for i := range maxPreviews + 1 {
		rec := makePreview(t, mux, `{"form_title":"p"}`)
		if i == 0 {
			var got struct{ URL string }
			_ = json.Unmarshal(rec.Body.Bytes(), &got)
			first = got.URL
		}
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, first, nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("the oldest preview outlived the cap: %d", rec.Code)
	}
}

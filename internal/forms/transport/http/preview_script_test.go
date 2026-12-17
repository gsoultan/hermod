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
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

// TestThePreviewRunsItsScriptInSafari: the builder frames the preview in a
// sandbox without allow-same-origin, so the page has an opaque origin. Safari
// (WebKit) matches CSP 'self' against that opaque origin, which matches
// nothing, so it refused /forms/_hermod/form.js and the preview ran without
// its script: no rules, no page steps, no "preview only" guard on submit.
// The preview now carries the script inline, allowed by its hash, which no
// browser ties to the page's origin.
func TestThePreviewRunsItsScriptInSafari(t *testing.T) {
	mux := previewMux(t)
	rec := makePreview(t, mux, `{"fields":[{"name":"n","label":"Your name","type":"text"}],"form_title":"Draft"}`)
	var got struct{ URL string }
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, got.URL, nil))
	body, csp := rec.Body.String(), rec.Header().Get("Content-Security-Policy")

	if strings.Contains(body, `src="`+formScriptPath+`"`) {
		t.Error("the preview loads its script by URL, which Safari refuses in the builder's sandbox")
	}
	if strings.Contains(strings.ToLower(string(formScript)), "</script") {
		t.Fatal("form.js holds </script>, which would end the inline copy early")
	}
	m := regexp.MustCompile(`(?s)<script>(.*?)</script>`).FindStringSubmatch(body)
	if m == nil || m[1] != string(formScript) {
		t.Fatal("the preview does not carry the form script inline")
	}
	sum := sha256.Sum256([]byte(m[1]))
	if want := "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"; !strings.Contains(csp, "script-src "+want) {
		t.Errorf("the preview's CSP does not allow the inline script by its hash: %q", csp)
	}
	if strings.Contains(csp, "script-src 'unsafe-inline'") {
		t.Errorf("the preview allows any inline script: %q", csp)
	}
}

// TestThePublicPageStillLoadsItsScriptByURL: only the preview inlines the
// script. The public page is not sandboxed, so 'self' works there, and a
// cached script is cheaper than one repeated in every page.
func TestThePublicPageStillLoadsItsScriptByURL(t *testing.T) {
	h, _ := handlerFor(map[string]string{"path": "contact", "fields": `[{"name":"n","label":"Your name","type":"text"}]`})
	body := page(t, h)
	if !strings.Contains(body, `<script src="`+formScriptPath+`" defer></script>`) {
		t.Error("the public page no longer loads the form script by URL")
	}
	if strings.Contains(body, "<script>") {
		t.Error("the public page carries inline script")
	}
}

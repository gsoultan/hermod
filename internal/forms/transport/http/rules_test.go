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
	"strings"
	"testing"

	"github.com/gsoultan/hermod/internal/api/handlers"
)

const ruledFields = `[
 {"name":"kind","label":"Kind","type":"one","options":["Person","Company"],"required":true},
 {"name":"company","label":"Company","type":"text","required":true,"dependsOn":"kind","operator":"eq","value":"Company"},
 {"name":"vat","label":"VAT number","type":"text","required":true,"dependsOn":"company","operator":"set"},
 {"name":"seats","label":"Seats","type":"number","number_kind":"integer"},
 {"name":"discount","label":"Discount code","type":"text","dependsOn":"seats","operator":"gt","value":"10"}
]`

// TestAFieldHiddenByItsRuleIsNotRequired: the builder's "show this field
// when" rule only ran in the preview. The public page showed every field and
// the server demanded every required one, so a person answering "Person"
// could not send the form without inventing a company.
func TestAFieldHiddenByItsRuleIsNotRequired(t *testing.T) {
	h, store := guarded(map[string]string{"fields": ruledFields})
	if rec := postJSON(t, h, `{"kind":"Person"}`); rec.Code != 202 {
		t.Fatalf("a person was refused: %d %s", rec.Code, rec.Body.String())
	}
	if got := storedData(t, store); len(got) != 1 || got["kind"] != "Person" {
		t.Errorf("stored %v", got)
	}
}

// TestAFieldShownByItsRuleIsChecked: once its rule shows a field, the
// field's own rules apply, including a rule that hangs off another shown field.
func TestAFieldShownByItsRuleIsChecked(t *testing.T) {
	h, _ := guarded(map[string]string{"fields": ruledFields})
	rec := postJSON(t, h, `{"kind":"Company"}`)
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "Company: this field is required") {
		t.Errorf("a company with no name answered %d %s", rec.Code, rec.Body.String())
	}
	rec = postJSON(t, h, `{"kind":"Company","company":"Acme"}`)
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "VAT number") {
		t.Errorf("a company with no VAT number answered %d %s", rec.Code, rec.Body.String())
	}
}

// TestAnAnswerToAHiddenFieldIsDropped: what a hidden field carries was not
// asked for, so a forged post cannot store it.
func TestAnAnswerToAHiddenFieldIsDropped(t *testing.T) {
	h, store := guarded(map[string]string{"fields": ruledFields})
	if rec := postJSON(t, h, `{"kind":"Person","company":"Acme","vat":"X","seats":3,"discount":"FREE"}`); rec.Code != 202 {
		t.Fatalf("answered %d %s", rec.Code, rec.Body.String())
	}
	got := storedData(t, store)
	for _, k := range []string{"company", "vat", "discount"} {
		if _, ok := got[k]; ok {
			t.Errorf("the hidden field %q was stored", k)
		}
	}
	h, store = guarded(map[string]string{"fields": ruledFields})
	if rec := postJSON(t, h, `{"kind":"Person","seats":12,"discount":"BULK"}`); rec.Code != 202 {
		t.Fatalf("answered %d", rec.Code)
	}
	if got := storedData(t, store); got["discount"] != "BULK" {
		t.Errorf("a shown field was dropped: %v", got)
	}
}

// TestThePageCarriesTheRulesAndPages: the page draws each rule for its script,
// splits the form at each page break, and loads the script from this server.
func TestThePageCarriesTheRulesAndPages(t *testing.T) {
	h, _ := handlerFor(map[string]string{"path": "contact", "fields": `[
		{"name":"kind","type":"one","options":["A","B"]},
		{"type":"page_break"},
		{"name":"x","type":"text","dependsOn":"kind","operator":"eq","value":"B \"q\""}
	]`})
	body := page(t, h, "contact")
	for _, want := range []string{
		`data-if="{&quot;field&quot;:&quot;kind&quot;,&quot;op&quot;:&quot;eq&quot;,&quot;value&quot;:&quot;B \&quot;q\&quot;&quot;}"`,
		`<section class="hf-page" data-page="1">`,
		`<section class="hf-page" data-page="2">`,
		`<script src="/forms/_hermod/form.js" defer></script>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
}

// TestTheFormScriptIsServedFromHermod: the page's policy runs script only
// from Hermod itself, so the script that applies the rules is served here.
func TestTheFormScriptIsServedFromHermod(t *testing.T) {
	h, _ := handlerFor(map[string]string{"path": "contact"})
	mux := http.NewServeMux()
	h.RegisterFormRoutes(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, formScriptPath, nil))
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/javascript") || !strings.Contains(rec.Body.String(), "data-if") {
		t.Errorf("the script answered %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	rec = httptest.NewRecorder()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/forms/contact", nil)
	r.SetPathValue("path", "contact")
	h.ServeFormPage(rec, r)
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self'") || strings.Contains(csp, "unsafe-inline' 'self'") {
		t.Errorf("the page's policy does not let it load the script, or allows inline script: %q", csp)
	}
}

// TestAHiddenUploadIsNotRequired: an upload field's rule hides it like any
// other field, so its "attach a file" no longer applies.
func TestAHiddenUploadIsNotRequired(t *testing.T) {
	h, _ := uploadForm(`{"name":"cv","label":"CV","type":"file","required":true,"dependsOn":"name","operator":"eq","value":"Grace"}`)
	if rec := multipartPost(t, h, nil); rec.Code != http.StatusAccepted {
		t.Errorf("a post with the upload hidden answered %d %s", rec.Code, rec.Body.String())
	}
	h, _ = uploadForm(`{"name":"cv","label":"CV","type":"file","required":true,"dependsOn":"name","operator":"eq","value":"Ada"}`)
	if rec := multipartPost(t, h, nil); rec.Code != http.StatusBadRequest {
		t.Errorf("a post with the upload shown and empty answered %d", rec.Code)
	}
}

// TestTheFormPageCanBeEmbedded: the embed script puts the form page in an
// iframe, but every response carried X-Frame-Options: DENY from the app's
// middleware, so an embedded form drew as a blank, refused frame.
func TestTheFormPageCanBeEmbedded(t *testing.T) {
	h, _ := handlerFor(map[string]string{"path": "contact"})
	mux := http.NewServeMux()
	h.RegisterFormRoutes(mux)
	app := (&handlers.Handler{}).SecurityHeadersMiddleware(mux)
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/forms/contact", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("answered %d", rec.Code)
	}
	if xfo := rec.Header().Get("X-Frame-Options"); xfo != "" {
		t.Errorf("the page forbids framing: X-Frame-Options %q", xfo)
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "frame-ancestors *") {
		t.Errorf("the page's policy does not allow framing: %q", csp)
	}
}

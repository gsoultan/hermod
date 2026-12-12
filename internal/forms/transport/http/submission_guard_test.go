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
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/gsoultan/hermod/internal/api/handlers"
	"github.com/gsoultan/hermod/internal/storage"
)

// ---------------------------------------------------------------------------
// What a form submission is checked against on the server.
//
// The builder's rules (required, email, choices, ranges, lengths) were only
// enforced by the browser, apart from "required". Anything posting straight to
// /api/forms/... skipped them, and could send keys the form never asked for,
// a body of any size, and a bot that never loaded the form page skipped the
// time check entirely, because the check only ran when its cookie was present.
// ---------------------------------------------------------------------------

const guardedFields = `[
 {"name":"email","label":"Email","type":"email","required":true},
 {"name":"message","label":"Message","type":"textarea","max_length":20},
 {"name":"topic","label":"Topic","type":"one","options":["Sales","Support"]},
 {"name":"tags","label":"Tags","type":"multiple","options":["a","b"]},
 {"name":"score","label":"Score","type":"scale","min":1,"max":5},
 {"name":"age","label":"Age","type":"number","number_kind":"integer"},
 {"name":"when","label":"When","type":"date"}
]`

func guarded(extra map[string]string) (*FormHandler, *recordingStore) {
	cfg := map[string]string{"path": "/api/forms/contact", "fields": guardedFields, "bot_protection": "false"}
	for k, v := range extra {
		cfg[k] = v
	}
	return handlerFor(cfg)
}

func postJSON(t *testing.T, h *FormHandler, body string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/forms/contact", strings.NewReader(body))
	r.SetPathValue("path", "contact")
	r.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.HandleForm(rec, r)
	return rec
}

func storedData(t *testing.T, s *recordingStore) map[string]any {
	t.Helper()
	if len(s.got) != 1 {
		t.Fatalf("%d submissions stored, want 1", len(s.got))
	}
	var m map[string]any
	if err := json.Unmarshal(s.got[0].Data, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestAnswersThatBreakTheFormsRulesAreRefused(t *testing.T) {
	for name, body := range map[string]string{
		"not an email":           `{"email":"nope"}`,
		"email with a header":    `{"email":"a@b.co\r\nBcc: x@y.z"}`,
		"text over its length":   `{"email":"a@b.co","message":"` + strings.Repeat("x", 21) + `"}`,
		"choice not offered":     `{"email":"a@b.co","topic":"Billing"}`,
		"one of several bad":     `{"email":"a@b.co","tags":["a","zzz"]}`,
		"scale under its range":  `{"email":"a@b.co","score":0}`,
		"scale over its range":   `{"email":"a@b.co","score":"6"}`,
		"number that is not one": `{"email":"a@b.co","age":"1; DROP TABLE users"}`,
		"integer with a point":   `{"email":"a@b.co","age":"1.5"}`,
		"date that is not one":   `{"email":"a@b.co","when":"tomorrow"}`,
		"object for a text":      `{"email":"a@b.co","message":{"$gt":""}}`,
	} {
		h, store := guarded(nil)
		rec := postJSON(t, h, body)
		if rec.Code != http.StatusBadRequest || len(store.got) != 0 {
			t.Errorf("%s: answered %d and stored %d submissions; want 400 and none", name, rec.Code, len(store.got))
		}
	}
}

func TestValidAnswersAreAccepted(t *testing.T) {
	h, store := guarded(nil)
	rec := postJSON(t, h, `{"email":"a@b.co","message":"hi","topic":"Sales","tags":["a","b"],"score":"3","age":"42","when":"2026-12-12"}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("answered %d: %s", rec.Code, rec.Body.String())
	}
	if got := storedData(t, store)["topic"]; got != "Sales" {
		t.Errorf("topic stored as %v", got)
	}
}

// TestKeysTheFormNeverAskedForAreDropped: a stored submission holds the form's
// own answers, not whatever else a sender added — nor the spam-check fields.
func TestKeysTheFormNeverAskedForAreDropped(t *testing.T) {
	h, store := guarded(map[string]string{"form_param_keys": "utm_source"})
	rec := postJSON(t, h, `{"email":"a@b.co","is_admin":true,"website":"","hf_token":"x","cf-turnstile-response":"y","utm_source":"ads"}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("answered %d: %s", rec.Code, rec.Body.String())
	}
	data := storedData(t, store)
	for _, k := range []string{"is_admin", "website", "hf_token", "cf-turnstile-response"} {
		if _, ok := data[k]; ok {
			t.Errorf("%q was stored with the submission", k)
		}
	}
	if data["utm_source"] != "ads" {
		t.Errorf("the parameter the form lists to keep, utm_source, was not kept: %v", data)
	}
}

// TestTheExtraParamsAreMergedIn: the source config promises its extra params
// are merged into what is submitted; nothing merged them.
func TestTheExtraParamsAreMergedIn(t *testing.T) {
	h, store := guarded(map[string]string{"form_extra_params": `{"channel":"lead","email":"spoof@x.y"}`})
	if rec := postJSON(t, h, `{"email":"a@b.co"}`); rec.Code != http.StatusAccepted {
		t.Fatalf("answered %d: %s", rec.Code, rec.Body.String())
	}
	data := storedData(t, store)
	if data["channel"] != "lead" {
		t.Errorf("extra param channel missing: %v", data)
	}
	if data["email"] != "a@b.co" {
		t.Errorf("an extra param replaced the visitor's own answer: %v", data["email"])
	}
}

func TestAnOversizeSubmissionIsRefused(t *testing.T) {
	h, store := guarded(map[string]string{"max_submission_mb": "1"})
	rec := postJSON(t, h, `{"email":"a@b.co","message":"`+strings.Repeat("x", 2<<20)+`"}`)
	if rec.Code != http.StatusRequestEntityTooLarge || len(store.got) != 0 {
		t.Errorf("a 2 MB body against a 1 MB limit answered %d and stored %d", rec.Code, len(store.got))
	}
}

// failingStore fails to save, with a driver error that names the database.
type failingStore struct{ recordingStore }

func (f *failingStore) CreateFormSubmission(context.Context, storage.FormSubmission) error {
	return errors.New(`pq: password authentication failed for user "hermod" at 10.0.0.7`)
}

// TestASaveErrorIsNotShownToTheVisitor: the driver's error went back to
// whoever posted the form, naming the database user and host.
func TestASaveErrorIsNotShownToTheVisitor(t *testing.T) {
	store := &failingStore{recordingStore{formStore: formStore{src: storage.Source{ID: "s", Type: "form",
		Config: map[string]string{"path": "contact", "bot_protection": "false"}}}}}
	h := NewFormHandler(&handlers.Handler{Storage: store, LogStorage: store})
	rec := postJSON(t, h, `{"a":"b"}`)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("answered %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "10.0.0.7") || strings.Contains(rec.Body.String(), "hermod") {
		t.Errorf("the visitor was shown the database error: %s", rec.Body.String())
	}
}

var tokenField = regexp.MustCompile(`name="hf_token" value="([^"]+)"`)

func browserPost(t *testing.T, h *FormHandler, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/forms/contact", strings.NewReader(form.Encode()))
	r.SetPathValue("path", "contact")
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.HandleForm(rec, r)
	return rec
}

// TestABrowserPostNeedsTheFormPagesToken: with no cookie the token and time
// checks were skipped, so a bot posting directly was never checked. The token
// is now signed into the page itself, which also works inside an iframe on
// another site, where the browser withholds the page's cookies.
func TestABrowserPostNeedsTheFormPagesToken(t *testing.T) {
	cfg := map[string]string{"path": "contact", "min_submit_time": "0"}

	h, store := handlerFor(cfg)
	if rec := browserPost(t, h, url.Values{"name": {"bot"}}); rec.Code != http.StatusForbidden || len(store.got) != 0 {
		t.Errorf("a post that never loaded the form answered %d", rec.Code)
	}
	if rec := browserPost(t, h, url.Values{"name": {"bot"}, "hf_token": {"1.2.forged"}}); rec.Code != http.StatusForbidden {
		t.Errorf("a forged token answered %d", rec.Code)
	}

	m := tokenField.FindStringSubmatch(page(t, h, "contact"))
	if m == nil {
		t.Fatal("the form page carries no token")
	}
	if rec := browserPost(t, h, url.Values{"name": {"person"}, "hf_token": {m[1]}}); rec.Code != http.StatusAccepted && rec.Code != http.StatusOK {
		t.Errorf("a post with the page's own token answered %d: %s", rec.Code, rec.Body.String())
	}
}

func TestAFormSentTooQuicklyIsRefused(t *testing.T) {
	h, store := handlerFor(map[string]string{"path": "contact", "min_submit_time": "60000"})
	m := tokenField.FindStringSubmatch(page(t, h, "contact"))
	if m == nil {
		t.Fatal("the form page carries no token")
	}
	if rec := browserPost(t, h, url.Values{"hf_token": {m[1]}}); rec.Code != http.StatusForbidden || len(store.got) != 0 {
		t.Errorf("a form sent the instant it loaded answered %d", rec.Code)
	}
}

// TestTheFormPageCannotRunInjectedScript: labels are escaped, and the page
// tells the browser to run no script at all, so a field configured with markup
// stays text even if escaping were ever missed.
func TestTheFormPageCannotRunInjectedScript(t *testing.T) {
	h, _ := handlerFor(map[string]string{"path": "contact",
		"form_title": `<script>alert(1)</script>`,
		"fields":     `[{"name":"x","label":"<img src=x onerror=alert(1)>","type":"text"}]`})
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/forms/contact", nil)
	r.SetPathValue("path", "contact")
	rec := httptest.NewRecorder()
	h.ServeFormPage(rec, r)
	body := rec.Body.String()
	if strings.Contains(body, "<script>alert") || strings.Contains(body, "<img src=x") {
		t.Errorf("markup from the form's config reached the page unescaped")
	}
	csp := rec.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src 'none'") && !strings.Contains(csp, "default-src 'none'") {
		t.Errorf("the form page sets no script-blocking Content-Security-Policy: %q", csp)
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Error("the form page does not set X-Content-Type-Options: nosniff")
	}
}

// TestAGETFilesNoSubmission: GET /api/forms/... was handled as a submission, so
// a link, a crawler or an <img> on any site filed one on every load.
func TestAGETFilesNoSubmission(t *testing.T) {
	h, store := handlerFor(map[string]string{"path": "contact", "bot_protection": "false"})
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/forms/contact?name=x", nil)
	r.SetPathValue("path", "contact")
	rec := httptest.NewRecorder()
	h.HandleForm(rec, r)
	if rec.Code != http.StatusMethodNotAllowed || len(store.got) != 0 {
		t.Errorf("a GET answered %d and filed %d submissions", rec.Code, len(store.got))
	}
}

// TestNumbersArriveAsNumbersWithoutLosingDigits: a number answer is stored as
// a JSON number, so the workflow can compare and sum it. One that a JavaScript
// number (a float64) cannot hold exactly — an ID or account number past
// 2^53, or a decimal with more digits than a double keeps — is stored as its
// text, digit for digit, rather than rounded.
func TestNumbersArriveAsNumbersWithoutLosingDigits(t *testing.T) {
	for in, want := range map[string]string{
		`"42"`:                    `42`,
		`42`:                      `42`,
		`"-3.25"`:                 `-3.25`,
		`"9007199254740991"`:      `9007199254740991`,
		`"9007199254740993"`:      `"9007199254740993"`,
		`"12345678901234567890"`:  `"12345678901234567890"`,
		`"0.1000000000000000055"`: `"0.1000000000000000055"`,
		`" 7 "`:                   `7`,
	} {
		h, store := handlerFor(map[string]string{"path": "contact", "bot_protection": "false",
			"fields": `[{"name":"n","label":"N","type":"number"}]`})
		if rec := postJSON(t, h, `{"n":`+in+`}`); rec.Code != http.StatusAccepted {
			t.Errorf("%s: answered %d: %s", in, rec.Code, rec.Body.String())
			continue
		}
		var raw map[string]json.RawMessage
		if err := json.Unmarshal(store.got[0].Data, &raw); err != nil {
			t.Fatal(err)
		}
		if got := string(raw["n"]); got != want {
			t.Errorf("number %s stored as %s, want %s", in, got, want)
		}
	}
}

// TestALongNumberSentAsJSONKeepsItsDigits: the JSON body itself was decoded
// into float64, which rounded 9007199254740993 to ...992 before any check.
func TestALongNumberSentAsJSONKeepsItsDigits(t *testing.T) {
	h, store := handlerFor(map[string]string{"path": "contact", "bot_protection": "false",
		"fields": `[{"name":"n","label":"N","type":"number","number_kind":"integer"}]`})
	if rec := postJSON(t, h, `{"n":9007199254740993}`); rec.Code != http.StatusAccepted {
		t.Fatalf("answered %d: %s", rec.Code, rec.Body.String())
	}
	var raw map[string]json.RawMessage
	_ = json.Unmarshal(store.got[0].Data, &raw)
	if got := string(raw["n"]); got != `"9007199254740993"` {
		t.Errorf("stored as %s, want \"9007199254740993\"", got)
	}
}

// TestStrictEmailVerificationChecksTheDomain: the builder offers "Strict Email
// Verification — check if the email domain exists", and nothing checked it.
func TestStrictEmailVerificationChecksTheDomain(t *testing.T) {
	was := domainAcceptsMail
	t.Cleanup(func() { domainAcceptsMail = was })
	domainAcceptsMail = func(_ context.Context, domain string) bool { return domain == "example.com" }

	fields := `[{"name":"email","label":"Email","type":"email","verify_email":true}]`
	h, store := handlerFor(map[string]string{"path": "contact", "bot_protection": "false", "fields": fields})
	if rec := postJSON(t, h, `{"email":"a@nowhere.invalid"}`); rec.Code != http.StatusBadRequest || len(store.got) != 0 {
		t.Errorf("an address at a domain that takes no mail answered %d", rec.Code)
	}
	if rec := postJSON(t, h, `{"email":"a@example.com"}`); rec.Code != http.StatusAccepted {
		t.Errorf("an address at a real domain answered %d: %s", rec.Code, rec.Body.String())
	}
}

// TestTheCaptchaIsShownWhenItIsChecked: a Turnstile secret made the server
// demand a captcha answer that the page never asked for, since it drew no
// widget, so every submission from the page was refused as a bot.
func TestTheCaptchaIsShownWhenItIsChecked(t *testing.T) {
	h, _ := handlerFor(map[string]string{"path": "contact", "turnstile_secret": "s", "turnstile_site_key": `0x4AAA"><script>`})
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/forms/contact", nil)
	r.SetPathValue("path", "contact")
	rec := httptest.NewRecorder()
	h.ServeFormPage(rec, r)
	body := rec.Body.String()
	if !strings.Contains(body, `class="cf-turnstile" data-sitekey="0x4AAA&quot;&gt;&lt;script&gt;"`) {
		t.Errorf("the page draws no captcha widget, or draws the site key unescaped:\n%s", body)
	}
	if !strings.Contains(body, `<script src="https://challenges.cloudflare.com/turnstile/v0/api.js" async defer></script>`) {
		t.Error("the page does not load the captcha script")
	}
	csp := rec.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src https://challenges.cloudflare.com") || strings.Contains(csp, "'unsafe-inline' https") {
		t.Errorf("the CSP does not allow exactly the captcha's script: %q", csp)
	}

	h, _ = handlerFor(map[string]string{"path": "contact"})
	rec = httptest.NewRecorder()
	h.ServeFormPage(rec, r)
	if strings.Contains(rec.Body.String(), "cf-turnstile") || strings.Contains(rec.Header().Get("Content-Security-Policy"), "cloudflare") {
		t.Error("a form with no captcha still loads one")
	}
}

// TestOnlyAWebAddressIsFollowedAfterSubmit: redirect_url went to the browser
// as it was saved, so a "javascript:" or protocol-relative value sent the
// visitor wherever it pointed. Only an http(s) address or a path on this site
// is followed; anything else falls back to the thank-you page.
func TestOnlyAWebAddressIsFollowedAfterSubmit(t *testing.T) {
	for redirect, follow := range map[string]bool{
		"https://example.com/thanks": true,
		"http://example.com/thanks":  true,
		"/thanks":                    true,
		"javascript:alert(1)":        false,
		"//evil.example/x":           false,
		"data:text/html,hi":          false,
		`/\evil.example`:             false,
	} {
		h, _ := guarded(map[string]string{"redirect_url": redirect})
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/forms/contact", strings.NewReader(`{"email":"a@b.co"}`))
		r.SetPathValue("path", "contact")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "text/html")
		rec := httptest.NewRecorder()
		h.HandleForm(rec, r)
		got := rec.Header().Get("Location")
		if follow && got != redirect {
			t.Errorf("%q: Location = %q, want it followed", redirect, got)
		}
		if !follow && (got != "" || !strings.Contains(rec.Body.String(), "Thank you")) {
			t.Errorf("%q was followed (Location %q, code %d)", redirect, got, rec.Code)
		}
	}
}

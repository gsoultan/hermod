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
	"net/url"
	"strings"
	"testing"

	"github.com/gsoultan/hermod/internal/api/handlers"
)

// ---------------------------------------------------------------------------
// Embedding a form on another website.
//
// The public page sent frame-ancestors *, so any site at all, a phishing page
// included, could show a Hermod form as its own. A form is now framed only by
// the websites its owner lists, and nothing that list holds can change what
// else the page's policy says.
// ---------------------------------------------------------------------------

// served answers a GET through the routes and middleware the app uses.
func served(t *testing.T, h *FormHandler, target string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	h.RegisterFormRoutes(mux)
	app := (&handlers.Handler{}).SecurityHeadersMiddleware(mux)
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, nil))
	return rec
}

func frameAncestorsOf(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	for d := range strings.SplitSeq(rec.Header().Get("Content-Security-Policy"), ";") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(d), "frame-ancestors"); ok {
			return strings.TrimSpace(v)
		}
	}
	t.Fatalf("the page sets no frame-ancestors: %q", rec.Header().Get("Content-Security-Policy"))
	return ""
}

// TestAFormIsFramedOnlyByHermodUntilWebsitesAreAllowed: with embedding off, or
// on with no website listed, only Hermod itself may frame the page, and the
// page says so in the older header as well.
func TestAFormIsFramedOnlyByHermodUntilWebsitesAreAllowed(t *testing.T) {
	for name, cfg := range map[string]map[string]string{
		"embedding never set":       {"path": "contact"},
		"embedding off with a list": {"path": "contact", "embed": "false", "embed_origins": "https://www.acme.com"},
		"embedding on, empty list":  {"path": "contact", "embed": "true"},
	} {
		h, _ := handlerFor(cfg)
		rec := served(t, h, "/forms/contact")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: answered %d", name, rec.Code)
		}
		if got := frameAncestorsOf(t, rec); got != "'self'" {
			t.Errorf("%s: frame-ancestors %q, want only 'self'", name, got)
		}
		// A browser too old to read frame-ancestors reads this instead.
		if xfo := rec.Header().Get("X-Frame-Options"); xfo != "SAMEORIGIN" {
			t.Errorf("%s: X-Frame-Options %q, want SAMEORIGIN", name, xfo)
		}
	}
}

// TestTheFormPageCanBeEmbedded: the embed script puts the form page in an
// iframe, but every response carried X-Frame-Options: DENY from the app's
// middleware, so an embedded form drew as a blank, refused frame. A listed
// website may frame it; X-Frame-Options would refuse even that one.
func TestTheFormPageCanBeEmbedded(t *testing.T) {
	h, _ := handlerFor(map[string]string{"path": "contact", "embed": "true",
		"embed_origins": "https://www.acme.com, https://*.shop.acme.com\nhttp://localhost:3000"})
	rec := served(t, h, "/forms/contact")
	if rec.Code != http.StatusOK {
		t.Fatalf("answered %d", rec.Code)
	}
	if xfo := rec.Header().Get("X-Frame-Options"); xfo != "" {
		t.Errorf("the page forbids framing: X-Frame-Options %q", xfo)
	}
	want := "'self' https://www.acme.com https://*.shop.acme.com http://localhost:3000"
	if got := frameAncestorsOf(t, rec); got != want {
		t.Errorf("frame-ancestors %q, want %q", got, want)
	}
}

// TestAnAllowedWebsiteCannotRewriteThePagesPolicy: the list is written into
// the Content-Security-Policy header. An entry carrying a ";" would start a
// directive of its own (script-src *), a quote a keyword ('unsafe-inline'), a
// bare "*" or a scheme would let every site in, and a plain http:// site can
// be impersonated on the network. Each is dropped; the good entry stays.
// Spaces and line breaks separate entries, so they cannot carry one either.
func TestAnAllowedWebsiteCannotRewriteThePagesPolicy(t *testing.T) {
	h, _ := handlerFor(map[string]string{"path": "contact", "embed": "true", "embed_origins": "https://www.acme.com"})
	clean := served(t, h, "/forms/contact").Header().Get("Content-Security-Policy")
	for _, bad := range []string{
		"https://evil.example; script-src *",
		"https://evil.example'unsafe-inline'",
		"'unsafe-inline'",
		"*",
		"https://*",
		"https:",
		"data:",
		"javascript:alert(1)",
		"https://evil.example/path",
		"https://evil.example?x=1",
		"https://user@evil.example",
		"http://evil.example",
		"https://evil.example%0d%0aSet-Cookie:x=1",
		"https://evil.example\x00",
		"https://ev\"il.example",
		"https://*.*.example",
		"https://evil.example:99999",
	} {
		h, _ := handlerFor(map[string]string{"path": "contact", "embed": "true",
			"embed_origins": bad + ",https://www.acme.com"})
		rec := served(t, h, "/forms/contact")
		csp := rec.Header().Get("Content-Security-Policy")
		if got := frameAncestorsOf(t, rec); got != "'self' https://www.acme.com" {
			t.Errorf("%q: frame-ancestors %q", bad, got)
		}
		if strings.Contains(csp, "evil") || strings.Contains(csp, "script-src *") || strings.Contains(csp, "script-src 'unsafe-inline'") {
			t.Errorf("%q reached the policy: %q", bad, csp)
		}
		if csp != clean {
			t.Errorf("%q changed the policy:\n got %q\nwant %q", bad, csp, clean)
		}
		if rec.Header().Get("Set-Cookie") != "" {
			t.Errorf("%q set a header", bad)
		}
	}
}

// TestTheThankYouPageIsFramedLikeTheForm: the page a post answers with is
// drawn in the same frame, so it is allowed the same websites and no others.
func TestTheThankYouPageIsFramedLikeTheForm(t *testing.T) {
	h, _ := guarded(map[string]string{"embed": "true", "embed_origins": "https://www.acme.com"})
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/forms/contact", strings.NewReader(`{"email":"a@b.co"}`))
	r.SetPathValue("path", "contact")
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "text/html")
	rec := httptest.NewRecorder()
	h.HandleForm(rec, r)
	if got := frameAncestorsOf(t, rec); got != "'self' https://www.acme.com" {
		t.Errorf("thank-you page frame-ancestors %q", got)
	}
}

// TestAScriptPostingStraightToTheFormIsRefused: a JSON post skipped the
// signed token and the time check, so a bot that never loaded the form only
// had to leave the trap field empty. With spam protection on it now needs the
// page's token too, unless the owner lets their own server post directly.
func TestAScriptPostingStraightToTheFormIsRefused(t *testing.T) {
	h, store := handlerFor(map[string]string{"path": "contact", "min_submit_time": "0"})
	if rec := postJSON(t, h, `{"name":"bot"}`); rec.Code != http.StatusForbidden || len(store.got) != 0 {
		t.Errorf("a direct JSON post answered %d and filed %d", rec.Code, len(store.got))
	}

	h, store = handlerFor(map[string]string{"path": "contact", "min_submit_time": "0", "allow_direct_posts": "true"})
	if rec := postJSON(t, h, `{"name":"server"}`); rec.Code != http.StatusAccepted || len(store.got) != 1 {
		t.Errorf("a direct post the owner allows answered %d: %s", rec.Code, rec.Body.String())
	}

	// A JSON post that carries the page's token is a form's own.
	h, store = handlerFor(map[string]string{"path": "contact", "min_submit_time": "0"})
	m := tokenField.FindStringSubmatch(page(t, h))
	if m == nil {
		t.Fatal("the form page carries no token")
	}
	if rec := postJSON(t, h, `{"name":"person","hf_token":"`+m[1]+`"}`); rec.Code != http.StatusAccepted || len(store.got) != 1 {
		t.Errorf("a JSON post with the page's token answered %d: %s", rec.Code, rec.Body.String())
	}
}

// TestAnEmbeddedFormMarksItsPosts: loaded with ?embed=1 the page carries a
// field saying so, which the answers never keep.
func TestAnEmbeddedFormMarksItsPosts(t *testing.T) {
	h, store := handlerFor(map[string]string{"path": "contact", "min_submit_time": "0",
		"fields": `[{"name":"name","label":"Name","type":"text"}]`})
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/forms/contact?embed=1", nil)
	r.SetPathValue("path", "contact")
	rec := httptest.NewRecorder()
	h.ServeFormPage(rec, r)
	if !strings.Contains(rec.Body.String(), `name="hf_embed" value="1"`) {
		t.Fatal("an embedded page does not mark its posts")
	}
	if strings.Contains(page(t, h), "hf_embed") {
		t.Error("the page on its own marks its posts as embedded")
	}
	m := tokenField.FindStringSubmatch(rec.Body.String())
	if rec := browserPost(t, h, url.Values{"name": {"Ada"}, "hf_token": {m[1]}, "hf_embed": {"1"}}); rec.Code >= 300 {
		t.Fatalf("answered %d: %s", rec.Code, rec.Body.String())
	}
	if _, kept := storedData(t, store)["hf_embed"]; kept {
		t.Error("the embed marker was stored as an answer")
	}
}

// TestAnEmbeddedFormTellsTheHostPageItWasSent: a redirect answered inside the
// frame moved only the frame, and the page around it never learned the form
// was sent. An embedded post is answered with the thank-you page, which hands
// the checked address to the form script to follow, escaped as an attribute.
func TestAnEmbeddedFormTellsTheHostPageItWasSent(t *testing.T) {
	for _, c := range []struct{ redirect, target, want string }{
		{"https://www.acme.com/thanks", "", `data-redirect="https://www.acme.com/thanks" data-target="page"`},
		{"https://www.acme.com/thanks", "frame", `data-redirect="https://www.acme.com/thanks" data-target="frame"`},
		{`https://www.acme.com/a"onload="x`, "", `data-redirect="https://www.acme.com/a&quot;onload=&quot;x"`},
		{"javascript:alert(1)", "", `data-redirect="" data-target="page"`},
		{"", "", `data-redirect="" data-target="page"`},
	} {
		h, _ := handlerFor(map[string]string{"path": "contact", "min_submit_time": "0",
			"redirect_url": c.redirect, "embed_redirect": c.target})
		m := tokenField.FindStringSubmatch(page(t, h))
		body := strings.NewReader(url.Values{"hf_token": {m[1]}, "hf_embed": {"1"}}.Encode())
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/forms/contact", body)
		r.SetPathValue("path", "contact")
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Accept", "text/html")
		rec := httptest.NewRecorder()
		h.HandleForm(rec, r)
		if loc := rec.Header().Get("Location"); loc != "" {
			t.Errorf("%q: the frame was redirected to %q", c.redirect, loc)
		}
		out := rec.Body.String()
		if !strings.Contains(out, "data-hermod-done") || !strings.Contains(out, c.want) {
			t.Errorf("%q: thank-you page lacks %s:\n%s", c.redirect, c.want, out)
		}
		if !strings.Contains(out, `<script src="`+formScriptPath+`"`) {
			t.Errorf("%q: the thank-you page does not load the form script", c.redirect)
		}
		if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self'") {
			t.Errorf("the thank-you page's script policy is not Hermod's own: %q", csp)
		}
	}
}

// TestTheEmbedScriptCanBeLoadedFromAnotherSite: the snippet pins the script
// with an integrity hash, and a browser checks a cross-site script's hash only
// when the script is served for CORS; without it the script was refused.
func TestTheEmbedScriptCanBeLoadedFromAnotherSite(t *testing.T) {
	h, _ := handlerFor(map[string]string{"path": "contact"})
	rec := served(t, h, embedScriptPath)
	if rec.Code != http.StatusOK {
		t.Fatalf("answered %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/javascript") {
		t.Errorf("Content-Type %q", ct)
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "*" || rec.Header().Get("Access-Control-Allow-Credentials") != "" {
		t.Errorf("CORS headers: %v", rec.Header())
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Error("no nosniff")
	}
	if rec.Body.String() != string(embedScript) {
		t.Error("served something other than the embed script")
	}
	if !strings.HasPrefix(embedScriptIntegrity, "sha384-") {
		t.Errorf("integrity %q", embedScriptIntegrity)
	}
}

// TestTheEmbedScriptTrustsOnlyItsOwnFrame: any page or frame can post a
// message to the host page. The script acts only on one that comes from
// Hermod's origin and from the frame it made, and follows only http(s).
func TestTheEmbedScriptTrustsOnlyItsOwnFrame(t *testing.T) {
	js := string(embedScript)
	for _, must := range []string{"e.origin !== origin", "e.source !== frame.contentWindow", "safeURL", "textContent"} {
		if !strings.Contains(js, must) {
			t.Errorf("the embed script lacks %q", must)
		}
	}
	for _, never := range []string{"innerHTML", "eval(", "document.write", "new Function"} {
		if strings.Contains(js, never) {
			t.Errorf("the embed script uses %q", never)
		}
	}
}

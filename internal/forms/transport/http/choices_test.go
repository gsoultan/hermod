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
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gsoultan/hermod/internal/api/handlers"
	"github.com/gsoultan/hermod/internal/storage"
)

// ---------------------------------------------------------------------------
// A choice field whose options come from an API or a database. The server
// loads them: the page shows them, and a submission is checked against them,
// so a value the source never offered is refused like a typed-in list's.
// ---------------------------------------------------------------------------

func cityAPI(t *testing.T, down *atomic.Bool) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if down != nil && down.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"JKT","name":"Jakarta <Raya>"},{"id":"BDG","name":"Bandung"}]}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func dynamicForm(t *testing.T, srv *httptest.Server, render string) *FormHandler {
	t.Helper()
	field := map[string]any{
		"name": "city", "label": "City", "type": "one", "required": true, "render": render,
		"options_source": map[string]any{"kind": "api", "url": srv.URL, "items_path": "data", "value_path": "id", "label_path": "name"},
	}
	b, _ := json.Marshal([]any{field})
	h, _ := handlerFor(map[string]string{"path": "/api/forms/contact", "fields": string(b), "bot_protection": "false"})
	h.options.Client = srv.Client() // the test server is on loopback, which the real client refuses
	return h
}

func TestLoadedChoicesAreDrawnWithTheirLabels(t *testing.T) {
	srv := cityAPI(t, nil)
	for _, render := range []string{"select", "radio"} {
		body := page(t, dynamicForm(t, srv, render))
		for _, want := range []string{`value="JKT"`, "Jakarta &lt;Raya&gt;", `value="BDG"`, "Bandung"} {
			if !strings.Contains(body, want) {
				t.Errorf("%s: the page lacks %q", render, want)
			}
		}
		if strings.Contains(body, srv.URL) {
			t.Errorf("%s: the page shows the API's address", render)
		}
	}
}

func TestASubmissionIsCheckedAgainstTheLoadedChoices(t *testing.T) {
	h := dynamicForm(t, cityAPI(t, nil), "select")
	if rec := postJSON(t, h, `{"city":"SBY"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("a city the API never offered answered %d", rec.Code)
	}
	if rec := postJSON(t, h, `{"city":"Bandung"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("a label is not a value; answered %d", rec.Code)
	}
	if rec := postJSON(t, h, `{"city":"BDG"}`); rec.Code != http.StatusAccepted {
		t.Fatalf("an offered city answered %d: %s", rec.Code, rec.Body.String())
	}
}

// When the choices cannot be loaded, the page says so instead of drawing an
// empty dropdown, and a submission is refused rather than taken unchecked.
func TestChoicesThatDoNotLoadAreNotTakenOnTrust(t *testing.T) {
	var down atomic.Bool
	down.Store(true)
	h := dynamicForm(t, cityAPI(t, &down), "select")
	if body := page(t, h); !strings.Contains(body, "could not be loaded") {
		t.Errorf("the page does not say the choices failed to load:\n%s", body)
	}
	rec := postJSON(t, h, `{"city":"JKT"}`)
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "try again") {
		t.Fatalf("answered %d: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "127.0.0.1") {
		t.Error("the visitor was told the API's address")
	}
}

func optionsTest(t *testing.T, h *FormHandler, user *storage.User, body string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/form-options/test", strings.NewReader(body))
	if user != nil {
		r = r.WithContext(contextWithUser(r, user))
	}
	rec := httptest.NewRecorder()
	h.TestOptions(rec, r)
	return rec
}

func TestTheBuilderCanTestAnOptionSource(t *testing.T) {
	srv := cityAPI(t, nil)
	h := dynamicForm(t, srv, "select")
	rec := optionsTest(t, h, nil, `{"source":{"kind":"api","url":"`+srv.URL+`","items_path":"data","value_path":"id","label_path":"name"}}`)
	var got struct {
		Options []struct{ Value, Label string }
		Count   int
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if rec.Code != http.StatusOK || got.Count != 2 || got.Options[0].Value != "JKT" {
		t.Fatalf("answered %d: %s", rec.Code, rec.Body.String())
	}
	rec = optionsTest(t, h, nil, `{"source":{"kind":"api","url":"`+srv.URL+`","items_path":"nope"}}`)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "nope") {
		t.Fatalf("a wrong path answered %d: %s", rec.Code, rec.Body.String())
	}
}

// Testing resolves the vhost's secrets and reads its connections, so an
// Editor of one vhost may not test against another.
func TestTestingAnOptionSourceStaysInTheCallersVHost(t *testing.T) {
	h := dynamicForm(t, cityAPI(t, nil), "select")
	editor := &storage.User{ID: "u1", Role: storage.RoleEditor, VHosts: []string{"sales"}}
	rec := optionsTest(t, h, editor, `{"vhost":"finance","source":{"kind":"api","url":"https://example.com"}}`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("answered %d", rec.Code)
	}
}

func contextWithUser(r *http.Request, u *storage.User) context.Context {
	return context.WithValue(r.Context(), handlers.UserContextKey, u)
}

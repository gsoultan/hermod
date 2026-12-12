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
	"net/url"
	"strings"
	"testing"

	"github.com/gsoultan/hermod/internal/api/handlers"
	"github.com/gsoultan/hermod/internal/storage"
)

// recordingStore keeps what was submitted, so a test can see what arrived.
type recordingStore struct {
	formStore
	got []storage.FormSubmission
}

func (r *recordingStore) CreateFormSubmission(_ context.Context, sub storage.FormSubmission) error {
	r.got = append(r.got, sub)
	return nil
}

func handlerFor(cfg map[string]string) (*FormHandler, *recordingStore) {
	store := &recordingStore{formStore: formStore{src: storage.Source{ID: "src-form", Type: "form", Config: cfg}}}
	return NewFormHandler(&handlers.Handler{Storage: store, LogStorage: store}), store
}

// page fetches the contact form every test here serves.
func page(t *testing.T, h *FormHandler) string {
	t.Helper()
	const path = "contact"
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/forms/"+path, nil)
	r.SetPathValue("path", path)
	rec := httptest.NewRecorder()
	h.ServeFormPage(rec, r)
	if rec.Code != http.StatusOK {
		t.Fatalf("form page answered %d: %s", rec.Code, rec.Body.String())
	}
	return rec.Body.String()
}

// TestThePublicPageShowsTheTitleTheBuilderSaved: the builder saves the title
// and description as form_title and form_description, while the public page
// read title and description, so every form built in the builder was shown as
// "Submit Form" with no description.
func TestThePublicPageShowsTheTitleTheBuilderSaved(t *testing.T) {
	h, _ := handlerFor(map[string]string{
		"path": "/api/forms/contact", "form_title": "Contact us", "form_description": "We reply in a day",
	})
	body := page(t, h)
	if !strings.Contains(body, "<h1>Contact us</h1>") || !strings.Contains(body, "We reply in a day") {
		t.Errorf("the page does not show the title and description saved by the builder:\n%s", body)
	}
}

// TestAPathSavedWithoutThePrefixIsFound: the path box suggests the full
// /api/forms/... path, but a path typed as just "contact" was saved as is and
// never matched, so the form answered "Form not found" for ever.
func TestAPathSavedWithoutThePrefixIsFound(t *testing.T) {
	for _, saved := range []string{"contact", "/contact", "/api/forms/contact", "api/forms/contact"} {
		h, _ := handlerFor(map[string]string{"path": saved})
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/forms/contact", nil)
		r.SetPathValue("path", "contact")
		rec := httptest.NewRecorder()
		h.ServeFormPage(rec, r)
		if rec.Code != http.StatusOK {
			t.Errorf("a form saved with path %q was not found at /forms/contact (%d)", saved, rec.Code)
		}
	}
}

// TestEveryChosenOptionArrives: a multiple-choice question sends one value per
// ticked option, and only the first was kept.
func TestEveryChosenOptionArrives(t *testing.T) {
	h, store := handlerFor(map[string]string{
		"path": "/api/forms/contact", "bot_protection": "false",
		"fields": `[{"name":"topics","label":"Topics","type":"multiple","options":["a","b","c"]}]`,
	})
	form := url.Values{"topics": {"a", "c"}}
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/forms/contact", strings.NewReader(form.Encode()))
	r.SetPathValue("path", "contact")
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.HandleForm(rec, r)
	if rec.Code != http.StatusAccepted || len(store.got) != 1 {
		t.Fatalf("submission answered %d: %s", rec.Code, rec.Body.String())
	}
	var data map[string]any
	if err := json.Unmarshal(store.got[0].Data, &data); err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(data["topics"])
	if string(got) != `["a","c"]` {
		t.Errorf("topics arrived as %s, want both ticked options [\"a\",\"c\"]", got)
	}
}

// wakingStore holds one parked workflow reading the form source.
type wakingStore struct {
	recordingStore
	wf storage.Workflow
}

func (w *wakingStore) ListWorkflows(context.Context, storage.CommonFilter) ([]storage.Workflow, int, error) {
	return []storage.Workflow{w.wf}, 1, nil
}
func (w *wakingStore) UpdateWorkflow(_ context.Context, wf storage.Workflow) error {
	w.wf = wf
	return nil
}

// TestASubmissionWakesAParkedWorkflow: a workflow that idles is parked and
// reads nothing. Webhooks wake it when something arrives; the form handler
// did not, so a form's submissions waited until someone started the workflow
// by hand.
func TestASubmissionWakesAParkedWorkflow(t *testing.T) {
	store := &wakingStore{
		recordingStore: recordingStore{formStore: formStore{src: storage.Source{
			ID: "src-form", Type: "form", Config: map[string]string{"path": "contact", "bot_protection": "false"},
		}}},
		wf: storage.Workflow{ID: "wf", Status: "Parked", Nodes: []storage.WorkflowNode{{Type: "source", RefID: "src-form"}}},
	}
	h := NewFormHandler(&handlers.Handler{Storage: store, LogStorage: store})
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/forms/contact", strings.NewReader(`{"a":"b"}`))
	r.SetPathValue("path", "contact")
	r.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.HandleForm(rec, r)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("submission answered %d: %s", rec.Code, rec.Body.String())
	}
	if store.wf.Status == "Parked" {
		t.Error("the parked workflow reading this form was left parked, so the submission is never read")
	}
}

// TestThePageCarriesTheParametersTheFormKeeps: the form keeps listed query
// parameters (utm_source, campaign...), but the page dropped its own query
// string, so none ever reached a submission sent from it.
func TestThePageCarriesTheParametersTheFormKeeps(t *testing.T) {
	h, _ := handlerFor(map[string]string{"path": "contact", "form_param_keys": "utm_source"})
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, `/forms/contact?utm_source=ads%22%3E&other=x`, nil)
	r.SetPathValue("path", "contact")
	rec := httptest.NewRecorder()
	h.ServeFormPage(rec, r)
	body := rec.Body.String()
	if !strings.Contains(body, `name="utm_source" value="ads&quot;&gt;"`) {
		t.Errorf("the listed parameter is not carried by the page, escaped:\n%s", body)
	}
	if strings.Contains(body, `name="other"`) {
		t.Error("a parameter the form does not list was carried")
	}
}

// TestTheLongTextFieldIsDrawnWithItsLimits: the builder's long text field is a
// textarea, and the page tells the browser the same limits the server checks.
func TestTheLongTextFieldIsDrawnWithItsLimits(t *testing.T) {
	h := &FormHandler{Handler: &handlers.Handler{}}
	got := h.RenderField(FormField{Name: "message", Label: "Message", Type: "textarea", MinLength: 10, MaxLength: 2000, Rows: 6})
	for _, want := range []string{`<textarea id="message" name="message"`, `minlength="10"`, `maxlength="2000"`, `rows="6"`} {
		if !strings.Contains(got, want) {
			t.Errorf("long text field drawn without %s:\n%s", want, got)
		}
	}
}

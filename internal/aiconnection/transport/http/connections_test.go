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
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/gsoultan/hermod/internal/api/handlers"
	"github.com/gsoultan/hermod/internal/storage"
	sqlstore "github.com/gsoultan/hermod/internal/storage/sql"
	"github.com/gsoultan/hermod/pkg/llm/connections"
)

// ---------------------------------------------------------------------------
// AI connections over the API: an Editor of a vhost saves, tests and deletes
// its connections; anyone with the vhost may read them; only an Administrator
// says where data may go, or where a connection handles it.
// ---------------------------------------------------------------------------

type apiStore struct {
	storage.Storage
	storage.AISettingsStore
	audits []storage.AuditLog
}

func (s *apiStore) CreateAuditLog(_ context.Context, l storage.AuditLog) error {
	s.audits = append(s.audits, l)
	return nil
}
func (s *apiStore) CreateLog(context.Context, storage.Log) error { return nil }

func newAPI(t *testing.T) (http.Handler, *apiStore) {
	t.Helper()
	db, err := sql.Open("sqlite", fmt.Sprintf("file:aiconnapi_%s?mode=memory&cache=shared", t.Name()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	st := sqlstore.NewSQLStorage(db, "sqlite")
	if err := st.Init(t.Context()); err != nil {
		t.Fatal(err)
	}
	store := &apiStore{Storage: st, AISettingsStore: st.(storage.AISettingsStore)}
	mux := http.NewServeMux()
	NewHandler(&handlers.Handler{Storage: store, LogStorage: store}).RegisterRoutes(mux)
	return mux, store
}

var (
	admin   = &storage.User{ID: "u-admin", Username: "root", Role: storage.RoleAdministrator, VHosts: []string{"*"}}
	editorA = &storage.User{ID: "u-ed-a", Username: "ada", Role: storage.RoleEditor, VHosts: []string{"tenant-a"}}
	editorB = &storage.User{ID: "u-ed-b", Username: "bob", Role: storage.RoleEditor, VHosts: []string{"tenant-b"}}
	viewerA = &storage.User{ID: "u-vw-a", Username: "vic", Role: storage.RoleViewer, VHosts: []string{"tenant-a"}}
	worker  = &storage.User{ID: "worker:w-1", Username: "worker", Role: storage.RoleViewer}
)

func call(h http.Handler, user *storage.User, method, path, body string) *httptest.ResponseRecorder {
	ctx := context.Background()
	if user != nil {
		ctx = context.WithValue(ctx, handlers.UserContextKey, user)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequestWithContext(ctx, method, path, bytes.NewBufferString(body)))
	return w
}

const (
	base    = "/api/vhosts/tenant-a/ai/"
	ollama  = `{"provider":"ollama","model":"llama3.3"}`
	bedrock = `{"provider":"bedrock","region":"eu-central-1","model":"amazon.nova-lite-v1:0","api_key":"{{secret.BEDROCK}}"}`
	openai  = `{"provider":"openai","model":"gpt-5","api_key":"{{secret.OPENAI}}"}`
)

func decode(t *testing.T, w *httptest.ResponseRecorder) view {
	t.Helper()
	if w.Code != http.StatusOK {
		t.Fatalf("answered %d %s", w.Code, w.Body)
	}
	var v view
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestSavingListingAndTheRule(t *testing.T) {
	h, store := newAPI(t)
	decode(t, call(h, editorA, http.MethodPut, base+"connections/house%20model", ollama))
	decode(t, call(h, editorA, http.MethodPut, base+"connections/bedrock", bedrock))
	decode(t, call(h, editorA, http.MethodPut, base+"connections/openai", openai))
	decode(t, call(h, admin, http.MethodPut, base+"residency", `{"restricted":true,"regions":["EU-*","eu-*"]}`))

	v := decode(t, call(h, viewerA, http.MethodGet, base+"connections", ""))
	got := map[string]string{}
	for _, c := range v.Connections {
		got[c.Name] = fmt.Sprint(c.Place, " ", c.Allowed)
		if c.UpdatedBy != "ada" || c.UpdatedAt.IsZero() {
			t.Errorf("%s: saved by %q at %v", c.Name, c.UpdatedBy, c.UpdatedAt)
		}
	}
	want := map[string]string{"house model": "self-hosted true", "bedrock": "eu-central-1 true", "openai": " false"}
	if len(got) != 3 || got["house model"] != want["house model"] || got["bedrock"] != want["bedrock"] || got["openai"] != want["openai"] {
		t.Errorf("connections = %v, want %v", got, want)
	}
	if !v.Residency.Restricted || len(v.Residency.Regions) != 1 || v.Residency.Regions[0] != "eu-*" {
		t.Errorf("rule = %+v", v.Residency)
	}
	if len(store.audits) != 4 || store.audits[3].EntityID != "tenant-a" || !strings.Contains(store.audits[3].Payload, "ai_residency_before") {
		t.Errorf("audits = %+v", store.audits)
	}
}

func TestAccess(t *testing.T) {
	h, _ := newAPI(t)
	cases := []struct {
		name         string
		user         *storage.User
		method, path string
		body         string
		want         int
	}{
		{"viewer may not save", viewerA, http.MethodPut, base + "connections/x", ollama, http.StatusForbidden},
		{"viewer may not test", viewerA, http.MethodPost, base + "connections/test", ollama, http.StatusForbidden},
		{"viewer may not delete", viewerA, http.MethodDelete, base + "connections/x", "", http.StatusForbidden},
		{"another vhost's editor may not read", editorB, http.MethodGet, base + "connections", "", http.StatusForbidden},
		{"another vhost's editor may not save", editorB, http.MethodPut, base + "connections/x", ollama, http.StatusForbidden},
		{"anonymous", nil, http.MethodGet, base + "connections", "", http.StatusForbidden},
		{"an editor may not change the rule", editorA, http.MethodPut, base + "residency", `{"restricted":false}`, http.StatusForbidden},
		{"an editor may not declare a location", editorA, http.MethodPut, base + "connections/x", `{"provider":"ollama","declared_location":"self-hosted"}`, http.StatusForbidden},
		{"all is not a vhost", admin, http.MethodGet, "/api/vhosts/all/ai/connections", "", http.StatusBadRequest},
		{"a key instead of a secret", editorA, http.MethodPut, base + "connections/x", `{"provider":"openai","api_key":"sk-live"}`, http.StatusBadRequest},
		{"not JSON", editorA, http.MethodPut, base + "connections/x", `nope`, http.StatusBadRequest},
		{"a region that is none", admin, http.MethodPut, base + "residency", `{"restricted":true,"regions":["*"]}`, http.StatusBadRequest},
		{"deleting what is not there", editorA, http.MethodDelete, base + "connections/x", "", http.StatusNotFound},
		{"a person cannot use the worker route", admin, http.MethodGet, "/api/worker/vhosts/tenant-a/ai/settings", "", http.StatusForbidden},
	}
	for _, c := range cases {
		w := call(h, c.user, c.method, c.path, c.body)
		if w.Code != c.want {
			t.Errorf("%s: %d %s, want %d", c.name, w.Code, w.Body, c.want)
		}
		if strings.Contains(w.Body.String(), "sk-live") {
			t.Errorf("%s: the answer repeats the key", c.name)
		}
	}
}

// An administrator vouches for where one connection handles data. An editor
// who could then point it somewhere else would carry that word along.
func TestAnEditorCannotRepointAConnectionAnAdministratorVouchedFor(t *testing.T) {
	h, _ := newAPI(t)
	path := base + "connections/gateway"
	body := func(url, model, location string) string {
		return fmt.Sprintf(`{"provider":"openai_compatible","base_url":%q,"model":%q,"declared_location":%q}`, url, model, location)
	}
	decode(t, call(h, admin, http.MethodPut, path, body("https://llm.example.com/v1", "m", "self-hosted")))
	for name, c := range map[string]struct {
		body string
		want int
	}{
		"another address":        {body("https://elsewhere.example.net/v1", "m", "self-hosted"), http.StatusForbidden},
		"without the word":       {body("https://llm.example.com/v1", "m", ""), http.StatusForbidden},
		"another model is fine":  {body("https://llm.example.com/v1", "m2", "self-hosted"), http.StatusOK},
		"testing another server": {`{"name":"gateway","provider":"openai_compatible","base_url":"https://elsewhere.example.net/v1","model":"m","declared_location":"self-hosted"}`, 0},
	} {
		method, p, want := http.MethodPut, path, c.want
		if want == 0 {
			method, p, want = http.MethodPost, base+"connections/test", http.StatusForbidden
		}
		if w := call(h, editorA, method, p, c.body); w.Code != want {
			t.Errorf("%s: %d %s, want %d", name, w.Code, w.Body, want)
		}
	}
}

func TestAConnectionInUseIsNotDeleted(t *testing.T) {
	h, store := newAPI(t)
	decode(t, call(h, editorA, http.MethodPut, base+"connections/main", ollama))
	step := []storage.WorkflowNode{{ID: "n", Type: "transformation", Config: map[string]any{"transType": "ai_prompt", "connection": "main"}}}
	for _, wf := range []storage.Workflow{{ID: "w1", Name: "Orders", VHost: "tenant-a", Nodes: step}, {ID: "w2", Name: "Theirs", VHost: "tenant-b", Nodes: step}} {
		if err := store.CreateWorkflow(t.Context(), wf); err != nil {
			t.Fatal(err)
		}
	}
	v := decode(t, call(h, viewerA, http.MethodGet, base+"connections", ""))
	if len(v.Connections) != 1 || len(v.Connections[0].UsedBy) != 1 || v.Connections[0].UsedBy[0].Name != "Orders" {
		t.Fatalf("used by %+v, want Orders alone", v.Connections)
	}
	w := call(h, editorA, http.MethodDelete, base+"connections/main", "")
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "Orders") {
		t.Fatalf("DELETE = %d %s", w.Code, w.Body)
	}
	if err := store.DeleteWorkflow(t.Context(), "w1"); err != nil {
		t.Fatal(err)
	}
	if v := decode(t, call(h, editorA, http.MethodDelete, base+"connections/main", "")); len(v.Connections) != 0 {
		t.Fatalf("still there: %+v", v.Connections)
	}
}

func TestTestingAConnection(t *testing.T) {
	h, _ := newAPI(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"model":"served","choices":[{"message":{"content":"OK"}}]}`))
	}))
	t.Cleanup(srv.Close)
	run := func(body string) testResult {
		t.Helper()
		w := call(h, editorA, http.MethodPost, base+"connections/test", body)
		if w.Code != http.StatusOK {
			t.Fatalf("test = %d %s", w.Code, w.Body)
		}
		var res testResult
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
			t.Fatal(err)
		}
		return res
	}
	if res := run(fmt.Sprintf(`{"provider":"openai_compatible","base_url":%q,"model":"m"}`, srv.URL)); !res.OK || res.Model != "served" {
		t.Errorf("a working server: %+v", res)
	}
	if res := run(openai); res.OK || !strings.Contains(res.Error, "secret") {
		t.Errorf("a secret the vhost lacks: %+v", res)
	}
	decode(t, call(h, admin, http.MethodPut, base+"residency", `{"restricted":true}`))
	if res := run(openai); res.OK || !strings.Contains(res.Error, "residency") {
		t.Errorf("a provider the rule forbids: %+v", res)
	}
}

func TestAWorkerReadsTheSettings(t *testing.T) {
	h, _ := newAPI(t)
	decode(t, call(h, editorA, http.MethodPut, base+"connections/main", bedrock))
	w := call(h, worker, http.MethodGet, "/api/worker/vhosts/tenant-a/ai/settings", "")
	var s connections.Settings
	if err := json.Unmarshal(w.Body.Bytes(), &s); w.Code != http.StatusOK || err != nil {
		t.Fatalf("%d %s (%v)", w.Code, w.Body, err)
	}
	if c, ok := s.Find("main"); !ok || c.APIKey != "{{secret.BEDROCK}}" {
		t.Fatalf("settings = %+v", s)
	}
}

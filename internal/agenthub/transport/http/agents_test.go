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
	"time"

	_ "modernc.org/sqlite"

	"github.com/gsoultan/hermod/internal/agenthub"
	"github.com/gsoultan/hermod/internal/api/handlers"
	"github.com/gsoultan/hermod/internal/storage"
	sqlstore "github.com/gsoultan/hermod/internal/storage/sql"
	pb "github.com/gsoultan/hermod/pkg/agent/proto"
)

// ---------------------------------------------------------------------------
// Agents over the API: an Editor of a vhost adds an agent and is shown its
// token once, claims its devices and replaces or revokes the token; anyone
// with the vhost may see its agents; nobody else may do either.
// ---------------------------------------------------------------------------

type fullStore interface {
	storage.Storage
	storage.AgentStore
}

type apiStore struct {
	fullStore
	audits []storage.AuditLog
}

func (s *apiStore) CreateAuditLog(_ context.Context, l storage.AuditLog) error {
	s.audits = append(s.audits, l)
	return nil
}
func (s *apiStore) CreateLog(context.Context, storage.Log) error { return nil }

func newAPI(t *testing.T) (*Handler, *apiStore) {
	t.Helper()
	db, err := sql.Open("sqlite", fmt.Sprintf("file:agentapi_%s?mode=memory&cache=shared", t.Name()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	st := sqlstore.NewSQLStorage(db, "sqlite")
	if err := st.Init(t.Context()); err != nil {
		t.Fatal(err)
	}
	store := &apiStore{fullStore: st.(fullStore)}
	hub := agenthub.New(func() any { return store }, nil)
	return NewHandler(&handlers.Handler{Storage: store, LogStorage: store}, hub), store
}

var (
	admin   = &storage.User{ID: "u-admin", Username: "root", Role: storage.RoleAdministrator, VHosts: []string{"*"}}
	editorA = &storage.User{ID: "u-ed-a", Username: "ada", Role: storage.RoleEditor, VHosts: []string{"plant"}}
	editorB = &storage.User{ID: "u-ed-b", Username: "bob", Role: storage.RoleEditor, VHosts: []string{"office"}}
	viewerA = &storage.User{ID: "u-vw-a", Username: "vic", Role: storage.RoleViewer, VHosts: []string{"plant"}}
)

func call(h http.HandlerFunc, user *storage.User, method string, path map[string]string, body string) *httptest.ResponseRecorder {
	ctx := context.Background()
	if user != nil {
		ctx = context.WithValue(ctx, handlers.UserContextKey, user)
	}
	r := httptest.NewRequestWithContext(ctx, method, "/api/agents", bytes.NewBufferString(body))
	for k, v := range path {
		r.SetPathValue(k, v)
	}
	w := httptest.NewRecorder()
	h(w, r)
	return w
}

func create(t *testing.T, h *Handler, user *storage.User, vhost, name string) createResponse {
	t.Helper()
	w := call(h.CreateAgent, user, http.MethodPost, map[string]string{"vhost": vhost}, `{"name":"`+name+`"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("POST = %d %s", w.Code, w.Body)
	}
	var out createResponse
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestAnEditorAddsAnAgentAndIsShownItsTokenOnce(t *testing.T) {
	h, store := newAPI(t)
	out := create(t, h, editorA, "plant", "Line 1")
	if out.Agent.ID == "" || out.Agent.VHost != "plant" || out.Agent.Name != "Line 1" || out.Agent.CreatedBy != "ada" {
		t.Fatalf("agent = %+v", out.Agent)
	}
	if id, ok := storage.AgentIDFromToken(out.Token); !ok || id != out.Agent.ID {
		t.Fatalf("token %q does not name agent %q", out.Token, out.Agent.ID)
	}
	saved, err := store.GetAgent(t.Context(), out.Agent.ID)
	if err != nil || saved.TokenHash != storage.HashAgentToken(out.Token) {
		t.Fatalf("stored = %+v, %v", saved, err)
	}

	w := call(h.GetAgent, viewerA, http.MethodGet, map[string]string{"id": out.Agent.ID}, "")
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), out.Token) ||
		strings.Contains(w.Body.String(), saved.TokenHash) {
		t.Fatalf("GET = %d %s: the token or its hash is shown again", w.Code, w.Body)
	}
	if len(store.audits) != 1 || store.audits[0].EntityID != out.Agent.ID || store.audits[0].EntityType != "agent" ||
		store.audits[0].VHost != "plant" || strings.Contains(store.audits[0].Payload, out.Token) {
		t.Fatalf("audits = %+v", store.audits)
	}
}

func TestDevicesAreClaimedAndValidated(t *testing.T) {
	h, store := newAPI(t)
	out := create(t, h, editorA, "plant", "Line 1")
	id := map[string]string{"id": out.Agent.ID}
	body := `{"name":"Line one","devices":[{"device_id":"usb:0403:6001:A1","kind":"serial","name":"scale",
		"enabled":true,"serial":{"baud_rate":9600},"framing":{"kind":"delimiter","delimiter_hex":"0d0a"}}]}`
	w := call(h.UpdateAgent, editorA, http.MethodPut, id, body)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT = %d %s", w.Code, w.Body)
	}
	saved, _ := store.GetAgent(t.Context(), out.Agent.ID)
	if saved.Name != "Line one" || len(saved.Devices) != 1 || saved.Devices[0].Framing.DelimiterHex != "0d0a" {
		t.Fatalf("stored = %+v", saved)
	}
	bad := `{"name":"x","devices":[{"device_id":"d","kind":"serial","serial":{"baud_rate":0}}]}`
	if w := call(h.UpdateAgent, editorA, http.MethodPut, id, bad); w.Code != http.StatusBadRequest {
		t.Fatalf("invalid settings: %d %s", w.Code, w.Body)
	}
}

func TestReplacingTheTokenRevokesTheOldOne(t *testing.T) {
	h, store := newAPI(t)
	out := create(t, h, editorA, "plant", "Line 1")
	w := call(h.ReplaceToken, editorA, http.MethodPost, map[string]string{"id": out.Agent.ID}, "")
	if w.Code != http.StatusOK {
		t.Fatalf("POST token = %d %s", w.Code, w.Body)
	}
	var tok struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &tok)
	saved, _ := store.GetAgent(t.Context(), out.Agent.ID)
	if tok.Token == "" || tok.Token == out.Token || saved.TokenHash != storage.HashAgentToken(tok.Token) {
		t.Fatalf("new token %q, stored hash %q", tok.Token, saved.TokenHash)
	}
}

func TestAgentsAreListedPerVHostAndDeleted(t *testing.T) {
	h, store := newAPI(t)
	a := create(t, h, editorA, "plant", "A")
	create(t, h, editorB, "office", "B")
	w := call(h.ListAgents, viewerA, http.MethodGet, map[string]string{"vhost": "plant"}, "")
	var list []agentView
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || len(list) != 1 || list[0].Agent.Name != "A" {
		t.Fatalf("list = %d %s", w.Code, w.Body)
	}
	if w := call(h.DeleteAgent, editorA, http.MethodDelete, map[string]string{"id": a.Agent.ID}, ""); w.Code != http.StatusNoContent {
		t.Fatalf("DELETE = %d %s", w.Code, w.Body)
	}
	if _, err := store.GetAgent(t.Context(), a.Agent.ID); err == nil {
		t.Fatal("the agent is still stored")
	}
}

func TestAgentAccess(t *testing.T) {
	h, _ := newAPI(t)
	a := create(t, h, editorA, "plant", "A")
	id := map[string]string{"id": a.Agent.ID}
	plant := map[string]string{"vhost": "plant"}
	cases := []struct {
		name string
		fn   http.HandlerFunc
		user *storage.User
		path map[string]string
		body string
		want int
	}{
		{"admin lists any vhost", h.ListAgents, admin, plant, "", http.StatusOK},
		{"viewer reads its vhost", h.GetAgent, viewerA, id, "", http.StatusOK},
		{"viewer may not add", h.CreateAgent, viewerA, plant, `{"name":"x"}`, http.StatusForbidden},
		{"viewer may not change", h.UpdateAgent, viewerA, id, `{"name":"x"}`, http.StatusForbidden},
		{"viewer may not replace the token", h.ReplaceToken, viewerA, id, "", http.StatusForbidden},
		{"viewer may not delete", h.DeleteAgent, viewerA, id, "", http.StatusForbidden},
		{"other vhost may not list", h.ListAgents, editorB, plant, "", http.StatusForbidden},
		{"other vhost may not read", h.GetAgent, editorB, id, "", http.StatusNotFound},
		{"other vhost may not change", h.UpdateAgent, editorB, id, `{"name":"x"}`, http.StatusNotFound},
		{"other vhost may not take the token", h.ReplaceToken, editorB, id, "", http.StatusNotFound},
		{"other vhost may not delete", h.DeleteAgent, editorB, id, "", http.StatusNotFound},
		{"anonymous", h.ListAgents, nil, plant, "", http.StatusForbidden},
		{"all is not a vhost", h.CreateAgent, admin, map[string]string{"vhost": "all"}, `{"name":"x"}`, http.StatusBadRequest},
		{"no name", h.CreateAgent, editorA, plant, `{"name":""}`, http.StatusBadRequest},
		{"not JSON", h.CreateAgent, editorA, plant, `nope`, http.StatusBadRequest},
		{"missing agent", h.GetAgent, admin, map[string]string{"id": "nope"}, "", http.StatusNotFound},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if w := call(c.fn, c.user, http.MethodGet, c.path, c.body); w.Code != c.want {
				t.Fatalf("= %d %s, want %d", w.Code, w.Body, c.want)
			}
		})
	}
}

// An Editor can try a saved command from the API. Only saved commands on a
// device that allows them run; the attempt is audited.
func TestAnEditorRunsASavedCommand(t *testing.T) {
	h, store := newAPI(t)
	out := create(t, h, editorA, "plant", "Line 1")
	id := map[string]string{"id": out.Agent.ID}
	body := `{"name":"Line 1","devices":[{"device_id":"tcp:scale","kind":"tcp","name":"scale","enabled":true,
		"tcp":{"address":"10.0.0.9:4001","mode":"client"},"framing":{"kind":"line"},
		"allow_commands":true,"commands":[{"name":"tare","payload":"T\\r\\n"}]}]}`
	if w := call(h.UpdateAgent, editorA, http.MethodPut, id, body); w.Code != http.StatusOK {
		t.Fatalf("PUT = %d %s", w.Code, w.Body)
	}
	saved, _ := store.GetAgent(t.Context(), out.Agent.ID)
	if !saved.Devices[0].AllowCommands || saved.Devices[0].Commands[0].Payload != `T\r\n` {
		t.Fatalf("stored = %+v", saved.Devices[0])
	}
	run := func(user *storage.User, name string) *httptest.ResponseRecorder {
		return call(h.RunCommand, user, http.MethodPost,
			map[string]string{"id": out.Agent.ID, "device": "tcp:scale", "name": name}, `{"fields":{}}`)
	}
	if w := run(editorA, "tare"); w.Code != http.StatusConflict {
		t.Fatalf("offline agent: %d %s", w.Code, w.Body)
	}
	if w := run(editorA, "reboot"); w.Code != http.StatusBadRequest {
		t.Fatalf("unknown command: %d %s", w.Code, w.Body)
	}
	if w := run(viewerA, "tare"); w.Code != http.StatusForbidden {
		t.Fatalf("viewer: %d %s", w.Code, w.Body)
	}
	if w := run(editorB, "tare"); w.Code != http.StatusNotFound {
		t.Fatalf("other vhost: %d %s", w.Code, w.Body)
	}
	var tried []string
	for _, a := range store.audits {
		if a.Action == "command" {
			tried = append(tried, a.Payload)
		}
	}
	if len(tried) != 2 || !strings.Contains(tried[0], `"command":"tare"`) || !strings.Contains(tried[1], `"command":"reboot"`) {
		t.Fatalf("command audits = %q", tried)
	}
}

// A ZKTeco clock's Comm key is written once and never shown again: responses
// say only that one is set, and saving the device without it keeps it.
func TestCommKeyIsWriteOnly(t *testing.T) {
	h, store := newAPI(t)
	out := create(t, h, editorA, "plant", "Office")
	id := map[string]string{"id": out.Agent.ID}
	dev := func(key string) string {
		return `{"name":"Office","devices":[{"device_id":"zkteco:10.0.0.9:4370","kind":"zkteco","enabled":true,
			"zkteco":{"address":"10.0.0.9","comm_key":"` + key + `","time_zone":"Asia/Jakarta"}}]}`
	}
	w := call(h.UpdateAgent, editorA, http.MethodPut, id, dev("246810"))
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "246810") || !strings.Contains(w.Body.String(), `"comm_key_set":true`) {
		t.Fatalf("PUT = %d %s", w.Code, w.Body)
	}
	w = call(h.GetAgent, viewerA, http.MethodGet, id, "")
	if strings.Contains(w.Body.String(), "246810") || strings.Contains(w.Body.String(), "enc:") {
		t.Fatalf("GET shows the key: %s", w.Body)
	}
	for _, a := range store.audits {
		if strings.Contains(a.Payload, "246810") {
			t.Fatalf("the audit log holds the key: %s", a.Payload)
		}
	}
	// Saved again from the form, which never had the key.
	if w := call(h.UpdateAgent, editorA, http.MethodPut, id, dev("")); w.Code != http.StatusOK {
		t.Fatalf("PUT without key = %d %s", w.Code, w.Body)
	}
	saved, _ := store.GetAgent(t.Context(), out.Agent.ID)
	if saved.Devices[0].ZKTeco.CommKey != "246810" {
		t.Fatalf("the key was lost: %+v", saved.Devices[0].ZKTeco)
	}
	if w := call(h.UpdateAgent, editorA, http.MethodPut, id, dev("0")); w.Code != http.StatusOK {
		t.Fatalf("PUT 0 = %d %s", w.Code, w.Body)
	}
	if saved, _ = store.GetAgent(t.Context(), out.Agent.ID); saved.Devices[0].ZKTeco.CommKey != "" {
		t.Fatalf("0 did not clear the key: %+v", saved.Devices[0].ZKTeco)
	}
}

// A clock's device page shows its latest punches to anyone with the vhost.
func TestRecentPunchesAreReadPerClock(t *testing.T) {
	h, _ := newAPI(t)
	out := create(t, h, editorA, "plant", "Office")
	body := `{"name":"Office","devices":[{"device_id":"zkteco:10.0.0.9:4370","kind":"zkteco","enabled":true,
		"zkteco":{"address":"10.0.0.9"}},{"device_id":"tcp:plc","kind":"tcp","enabled":true,
		"tcp":{"address":"10.0.0.5:502","mode":"client"},"framing":{"kind":"line"}}]}`
	if w := call(h.UpdateAgent, editorA, http.MethodPut, map[string]string{"id": out.Agent.ID}, body); w.Code != http.StatusOK {
		t.Fatalf("PUT = %d %s", w.Code, w.Body)
	}
	at := func(device string) map[string]string { return map[string]string{"id": out.Agent.ID, "device": device} }
	w := call(h.RecentPunches, viewerA, http.MethodGet, at("zkteco:10.0.0.9:4370"), "")
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"punches":[]}` {
		t.Fatalf("GET = %d %s", w.Code, w.Body)
	}
	for name, c := range map[string]struct {
		user   *storage.User
		device string
		want   int
	}{
		"other vhost":    {editorB, "zkteco:10.0.0.9:4370", http.StatusNotFound},
		"unknown device": {viewerA, "zkteco:10.0.0.1:4370", http.StatusNotFound},
		"not a clock":    {viewerA, "tcp:plc", http.StatusBadRequest},
	} {
		if w := call(h.RecentPunches, c.user, http.MethodGet, at(c.device), ""); w.Code != c.want {
			t.Errorf("%s: %d %s, want %d", name, w.Code, w.Body, c.want)
		}
	}
}

func TestPunchViewsAreTheMessagesAFlowGets(t *testing.T) {
	raw := `{"type":"attendance","device_sn":"SN1","uid":7,"user_id":"1024","time":"2026-12-02T08:57:13","verify_code":1,"state_code":0,"work_code":0}`
	views := punchViews([]*pb.Record{
		{Raw: []byte(raw), ReceivedAtUnixNano: time.Date(2026, 12, 2, 1, 57, 14, 0, time.UTC).UnixNano()},
		{Raw: []byte("garbage")},
	}, "Asia/Jakarta")
	if len(views) != 2 || views[0]["time"] != "2026-12-02T08:57:13+07:00" || views[0]["verify"] != "fingerprint" ||
		views[0]["received_at"] != "2026-12-02T01:57:14Z" || views[1]["decode_error"] == nil {
		t.Fatalf("views = %v", views)
	}
}

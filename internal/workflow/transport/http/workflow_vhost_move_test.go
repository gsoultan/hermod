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
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/api/handlers"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/internal/workflow/vhostmove"
)

// Saving a workflow under another vhost used to rewrite the workflow row and
// nothing else. Its sources and sinks stayed in the old vhost: the new vhost's
// Connections page did not list them, its editor opened their steps blank, and
// the old vhost counted them as unused. This is the reachability test for the
// fix: real SQLite storage, the PUT the editor sends, and the rows afterwards.

func seedVHostMove(t *testing.T, store storage.Storage) storage.Workflow {
	t.Helper()
	ctx := t.Context()
	for _, s := range []storage.Source{
		{ID: "api", Name: "Students API", Type: "http", VHost: "academic", Active: true, Config: hermod.StringMap{"url": "https://students"}},
		{ID: "cdc", Name: "Academic Postgres", Type: "postgres", VHost: "academic", Active: true, Config: hermod.StringMap{"host": "pg", "use_cdc": "true"}, State: map[string]string{"lsn": "0/16B3748"}},
	} {
		if err := store.CreateSource(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range []storage.Sink{
		{ID: "mysql", Name: "Registrar MySQL", Type: "mysql", VHost: "academic", Active: true, Config: hermod.StringMap{"host": "reg", "password": "pw"}},
		{ID: "reg-db", Name: "Registrar DB", Type: "mysql", VHost: "register", Active: true, Config: hermod.StringMap{"host": "reg", "password": "pw"}},
		{ID: "kafka", Name: "Audit Kafka", Type: "kafka", VHost: "academic", Active: true, Config: hermod.StringMap{"brokers": "k:9092"}},
	} {
		if err := store.CreateSink(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	wf := storage.Workflow{ID: "enroll", Name: "Student enrollments sync", VHost: "academic", Nodes: []storage.WorkflowNode{
		{ID: "n1", Type: "source", RefID: "cdc"},
		{ID: "n2", Type: "source", RefID: "api"},
		{ID: "n3", Type: "sink", RefID: "mysql"},
		{ID: "n4", Type: "sink", RefID: "kafka"},
	}, Edges: []storage.WorkflowEdge{{ID: "e1", SourceID: "n1", TargetID: "n3"}, {ID: "e2", SourceID: "n2", TargetID: "n4"}}}
	for _, w := range []storage.Workflow{
		wf,
		{ID: "grades", Name: "Grades export", VHost: "academic", Nodes: []storage.WorkflowNode{{ID: "g1", Type: "source", RefID: "cdc"}}},
		{ID: "catalog", Name: "Course catalog", VHost: "academic", Nodes: []storage.WorkflowNode{{ID: "c1", Type: "sink", RefID: "kafka"}}},
	} {
		if err := store.CreateWorkflow(ctx, w); err != nil {
			t.Fatal(err)
		}
	}
	return wf
}

func putWorkflow(t *testing.T, mux *http.ServeMux, wf storage.Workflow) *httptest.ResponseRecorder {
	t.Helper()
	body, _ := json.Marshal(wf)
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, httptest.NewRequestWithContext(t.Context(), "PUT", "/api/workflows/"+wf.ID, bytes.NewReader(body)))
	return rr
}

func TestMovingAWorkflowTakesItsConnectionsAlong(t *testing.T) {
	store := newSQLiteStore(t, "vhostmove")
	wf := seedVHostMove(t, store)
	mux := handlerFor(store)

	wf.VHost = "register"
	rr := putWorkflow(t, mux, wf)
	if rr.Code != http.StatusOK {
		t.Fatalf("PUT = %d %s", rr.Code, rr.Body.String())
	}
	// Not embedding storage.Workflow: its UnmarshalJSON would take over.
	var resp struct {
		VHost     string          `json:"vhost"`
		VHostMove *vhostmove.Plan `json:"vhost_move"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.VHost != "register" || resp.VHostMove == nil || len(resp.VHostMove.Items) != 4 {
		t.Fatalf("the response does not say what happened to the connections: %s", rr.Body.String())
	}

	ctx := t.Context()
	saved, err := store.GetWorkflow(ctx, "enroll")
	if err != nil {
		t.Fatal(err)
	}
	ref := map[string]string{}
	for _, n := range saved.Nodes {
		ref[n.ID] = n.RefID
	}

	// Unshared: moved, same id.
	if s, _ := store.GetSource(ctx, "api"); s.VHost != "register" || ref["n2"] != "api" {
		t.Errorf("Students API: vhost %q, step points at %q", s.VHost, ref["n2"])
	}
	// Shared CDC source: stays, the step keeps its position.
	if s, _ := store.GetSource(ctx, "cdc"); s.VHost != "academic" || s.State["lsn"] != "0/16B3748" || ref["n1"] != "cdc" {
		t.Errorf("CDC source: %+v, step points at %q", s, ref["n1"])
	}
	// Register already had it: the flow uses register's, the old one is gone.
	if ref["n3"] != "reg-db" {
		t.Errorf("sink step points at %q, want reg-db", ref["n3"])
	}
	if _, err := store.GetSink(ctx, "mysql"); err == nil {
		t.Error("the replaced sink was not deleted")
	}
	// Shared: copied, and the original keeps serving the flow left behind.
	if c, err := store.GetSink(ctx, ref["n4"]); err != nil || ref["n4"] == "kafka" || c.VHost != "register" || c.Config["brokers"] != "k:9092" {
		t.Errorf("kafka copy %q: %+v %v", ref["n4"], c, err)
	}
	if s, _ := store.GetSink(ctx, "kafka"); s.VHost != "academic" {
		t.Errorf("the original kafka sink moved to %q", s.VHost)
	}
	if saved.VHost != "register" {
		t.Errorf("workflow vhost = %q", saved.VHost)
	}
}

func TestPlanEndpointShowsTheMoveWithoutMakingIt(t *testing.T) {
	store := newSQLiteStore(t, "vhostplan")
	wf := seedVHostMove(t, store)
	mux := handlerFor(store)

	body, _ := json.Marshal(map[string]any{"vhost": "register", "nodes": wf.Nodes})
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, httptest.NewRequestWithContext(t.Context(), "POST", "/api/workflows/enroll/vhost-move", bytes.NewReader(body)))
	if rr.Code != http.StatusOK {
		t.Fatalf("plan = %d %s", rr.Code, rr.Body.String())
	}
	var p vhostmove.Plan
	if err := json.Unmarshal(rr.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	actions := map[string]vhostmove.Action{}
	for _, it := range p.Items {
		actions[it.ID] = it.Action
	}
	want := map[string]vhostmove.Action{"cdc": vhostmove.Keep, "api": vhostmove.Move, "mysql": vhostmove.UseExisting, "kafka": vhostmove.Copy}
	for id, a := range want {
		if actions[id] != a {
			t.Errorf("%s: %s, want %s", id, actions[id], a)
		}
	}
	if s, _ := store.GetSource(t.Context(), "api"); s.VHost != "academic" {
		t.Error("asking for the plan moved a connection")
	}
}

func TestPlanEndpointRefusesAVHostTheCallerMayNotUse(t *testing.T) {
	store := newSQLiteStore(t, "vhostplanauth")
	seedVHostMove(t, store)
	mux := handlerFor(store)
	editor := &storage.User{ID: "u1", Username: "ed", Role: storage.RoleEditor, VHosts: []string{"academic"}}
	ctx := context.WithValue(t.Context(), handlers.UserContextKey, editor)

	body, _ := json.Marshal(map[string]any{"vhost": "register", "nodes": []storage.WorkflowNode{}})
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, httptest.NewRequestWithContext(ctx, "POST", "/api/workflows/enroll/vhost-move", bytes.NewReader(body)))
	if rr.Code != http.StatusForbidden {
		t.Fatalf("plan for a vhost the editor lacks = %d, want 403", rr.Code)
	}
}

func TestSavingInTheSameVHostTouchesNoConnection(t *testing.T) {
	store := newSQLiteStore(t, "vhostsame")
	wf := seedVHostMove(t, store)
	mux := handlerFor(store)
	rr := putWorkflow(t, mux, wf)
	if rr.Code != http.StatusOK {
		t.Fatalf("PUT = %d %s", rr.Code, rr.Body.String())
	}
	if strings.Contains(rr.Body.String(), "vhost_move") {
		t.Error("an ordinary save reported a move")
	}
	if s, _ := store.GetSource(t.Context(), "api"); s.VHost != "academic" {
		t.Error("an ordinary save moved a connection")
	}
}

func TestConnectionUsageEndpoint(t *testing.T) {
	store := newSQLiteStore(t, "connusage")
	seedVHostMove(t, store)
	mux := handlerFor(store)

	get := func(ctx context.Context, vhost string) *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, httptest.NewRequestWithContext(ctx, "GET", "/api/connections/usage?vhost="+vhost, nil))
		return rr
	}
	rr := get(t.Context(), "academic")
	if rr.Code != http.StatusOK {
		t.Fatalf("usage = %d %s", rr.Code, rr.Body.String())
	}
	var u vhostmove.Usage
	if err := json.Unmarshal(rr.Body.Bytes(), &u); err != nil {
		t.Fatal(err)
	}
	if u.Sources["cdc"].Total != 2 {
		t.Errorf("cdc used by %+v, want 2 flows", u.Sources["cdc"])
	}

	editor := &storage.User{ID: "u1", Username: "ed", Role: storage.RoleEditor, VHosts: []string{"register"}}
	ctx := context.WithValue(t.Context(), handlers.UserContextKey, editor)
	if rr := get(ctx, "academic"); rr.Code != http.StatusForbidden {
		t.Errorf("usage of a vhost the editor lacks = %d, want 403", rr.Code)
	}
	rr = get(ctx, "all")
	if rr.Code != http.StatusOK {
		t.Fatalf("usage of every vhost the editor has = %d", rr.Code)
	}
	u = vhostmove.Usage{}
	_ = json.Unmarshal(rr.Body.Bytes(), &u)
	if _, ok := u.Sources["cdc"]; ok {
		t.Error("counted a connection in a vhost the editor cannot use")
	}
}

// seedSecrets has the moving flow read two academic secrets: one through the
// source that moves, one through the sink that is copied because Course
// catalog keeps using it.
func seedSecrets(t *testing.T, store storage.Storage) (storage.Workflow, storage.VHostSecretStore) {
	t.Helper()
	wf := seedVHostMove(t, store)
	ctx := t.Context()
	api, _ := store.GetSource(ctx, "api")
	api.Config = hermod.StringMap{"url": "https://students", "token": "{{secret.API_TOKEN}}"}
	if err := store.UpdateSource(ctx, api); err != nil {
		t.Fatal(err)
	}
	kafka, _ := store.GetSink(ctx, "kafka")
	kafka.Config = hermod.StringMap{"brokers": "{{secret.KAFKA_BROKERS}}"}
	if err := store.UpdateSink(ctx, kafka); err != nil {
		t.Fatal(err)
	}
	vault, ok := store.(storage.VHostSecretStore)
	if !ok {
		t.Fatal("the SQL store holds no vhost secrets")
	}
	for name, value := range map[string]string{"API_TOKEN": "t0ken", "KAFKA_BROKERS": "k:9092"} {
		if err := vault.PutVHostSecret(ctx, storage.VHostSecret{VHost: "academic", Name: name, Value: value}); err != nil {
			t.Fatal(err)
		}
	}
	return wf, vault
}

func hasSecret(t *testing.T, vault storage.VHostSecretStore, vhost, name string) bool {
	t.Helper()
	_, err := vault.GetVHostSecret(t.Context(), vhost, name)
	return err == nil
}

// A move into a vhost without the secrets the flow reads used to be refused
// with every unresolved reference in one long message. Now the save copies
// them, and removes from academic the one nothing there reads any more.
func TestMovingAWorkflowTakesItsSecretsAlong(t *testing.T) {
	store := newSQLiteStore(t, "vhostsecrets")
	wf, vault := seedSecrets(t, store)
	mux := handlerFor(store)

	wf.VHost = "register"
	rr := putWorkflow(t, mux, wf)
	if rr.Code != http.StatusOK {
		t.Fatalf("PUT = %d %s", rr.Code, rr.Body.String())
	}
	var resp struct {
		VHostMove *vhostmove.Plan `json:"vhost_move"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil || resp.VHostMove == nil {
		t.Fatalf("no move report: %v %s", err, rr.Body.String())
	}
	if len(resp.VHostMove.Secrets) != 2 {
		t.Errorf("secrets in the report: %+v", resp.VHostMove.Secrets)
	}
	if strings.Contains(rr.Body.String(), "t0ken") || strings.Contains(rr.Body.String(), "k:9092") {
		t.Fatal("the response carries a secret's value")
	}
	for _, name := range []string{"API_TOKEN", "KAFKA_BROKERS"} {
		if !hasSecret(t, vault, "register", name) {
			t.Errorf("register has no %s", name)
		}
	}
	if hasSecret(t, vault, "academic", "API_TOKEN") {
		t.Error("academic kept API_TOKEN, which nothing there reads now")
	}
	if !hasSecret(t, vault, "academic", "KAFKA_BROKERS") {
		t.Error("academic lost KAFKA_BROKERS, which Course catalog's sink still reads")
	}
}

func TestKeepSecretsLeavesTheOldCopy(t *testing.T) {
	store := newSQLiteStore(t, "vhostkeep")
	wf, vault := seedSecrets(t, store)
	mux := handlerFor(store)

	wf.VHost = "register"
	body, _ := json.Marshal(wf)
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, httptest.NewRequestWithContext(t.Context(), "PUT", "/api/workflows/"+wf.ID+"?keep_secrets=API_TOKEN", bytes.NewReader(body)))
	if rr.Code != http.StatusOK {
		t.Fatalf("PUT = %d %s", rr.Code, rr.Body.String())
	}
	if !hasSecret(t, vault, "academic", "API_TOKEN") || !hasSecret(t, vault, "register", "API_TOKEN") {
		t.Error("keep_secrets=API_TOKEN did not leave a copy in both vhosts")
	}
}

// A secret no vhost has stops the save before anything is written, and the
// refusal is a list the editor can show, not one run-on sentence.
func TestAMissingSecretRefusesTheMoveWithAList(t *testing.T) {
	store := newSQLiteStore(t, "vhostmissing")
	wf, vault := seedSecrets(t, store)
	mux := handlerFor(store)

	wf.VHost = "register"
	wf.Nodes = append(wf.Nodes, storage.WorkflowNode{ID: "n9", Type: "transformation", Config: map[string]any{"label": "Mask email", "salt": "{{secret.EMAIL_SALT}}"}})
	rr := putWorkflow(t, mux, wf)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("PUT = %d %s", rr.Code, rr.Body.String())
	}
	var resp struct {
		Error     string          `json:"error"`
		VHostMove *vhostmove.Plan `json:"vhost_move"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil || resp.VHostMove == nil || resp.Error == "" {
		t.Fatalf("refusal without the plan: %v %s", err, rr.Body.String())
	}
	if len(resp.VHostMove.Problems) != 1 || resp.VHostMove.Problems[0].Subject != "EMAIL_SALT" {
		t.Errorf("problems = %+v", resp.VHostMove.Problems)
	}
	if hasSecret(t, vault, "register", "API_TOKEN") {
		t.Error("a refused move copied a secret")
	}
	if s, _ := store.GetSource(t.Context(), "api"); s.VHost != "academic" {
		t.Error("a refused move moved a connection")
	}
}

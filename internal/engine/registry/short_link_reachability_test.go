// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package registry

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/infra/evaluator"
)

// A Short Link step as the editor saves it, with the key typed in, from the
// database to what the sink receives: saving moves the key into the vhost's
// secrets, and the running step still sends it.
func TestAStoredShortLinkStepPutsTheShortURLInWhatTheSinkReceives(t *testing.T) {
	t.Cleanup(func() { evaluator.SetSecretSource(nil) })
	var (
		mu   sync.Mutex
		auth string
		sent map[string]any
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		auth = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&sent)
		_, _ = w.Write([]byte(`{"id":1,"code":"Ab3","short_url":"https://sho.rt/Ab3"}`))
	}))
	t.Cleanup(srv.Close)

	reg := newSimRegistry(t)
	store := reg.storage.(storage.Storage)
	if err := store.CreateWorkflow(t.Context(), storage.Workflow{
		ID: "wf-short", Name: "wf-short", VHost: "default",
		Nodes: []storage.WorkflowNode{
			{ID: "src", Type: "source", RefID: "src-1"},
			{ID: "short", Type: "transformation", Config: map[string]any{
				"transType": "short_link", "label": "Short Link", "baseUrl": srv.URL, "apiKey": "sk_typed",
				"url": "https://example.com/orders/{{.id}}", "expiresInDays": 30, "targetField": "short_url",
			}},
			{ID: "out", Type: "sink", RefID: "snk-1"},
		},
		Edges: []storage.WorkflowEdge{
			{ID: "e1", SourceID: "src", TargetID: "short"},
			{ID: "e2", SourceID: "short", TargetID: "out"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	wf, err := store.GetWorkflow(t.Context(), "wf-short")
	if err != nil {
		t.Fatal(err)
	}
	if raw, _ := json.Marshal(wf.Nodes); strings.Contains(string(raw), "sk_typed") {
		t.Errorf("the saved workflow holds the key: %s", raw)
	}

	out := &pipeSink{name: "out"}
	stop := startForeachPipeline(t, reg, wf, &oneShotAckSource{}, map[string]*pipeSink{"snk-1": out})
	defer stop()
	if !waitUntil(t, 10*time.Second, "the record at the sink", func() bool { return out.count() == 1 }) {
		t.FailNow()
	}

	mu.Lock()
	defer mu.Unlock()
	if auth != "Bearer sk_typed" {
		t.Errorf("Authorization = %q", auth)
	}
	if sent["url"] != "https://example.com/orders/order-1" || sent["expires_at"] == nil {
		t.Errorf("asked for %v", sent)
	}
	if raw, _ := json.Marshal(out.received()); !strings.Contains(string(raw), `"short_url":"https://sho.rt/Ab3"`) {
		t.Errorf("the sink received %s", raw)
	}
}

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
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/comm/message"
	"github.com/gsoultan/hermod/pkg/comm/transformer/genai"
	"github.com/gsoultan/hermod/pkg/llm/connections"
)

// Saved AI connections end to end, from where an operator sets them: a
// connection saved in the registry's store, whose key is a secret of the
// vhost, drives an ai_prompt node run through the engine's node path, with
// the registry's connections installed the way cmd/hermod installs them. The
// vhost's data residency rule then stops the same node before the provider
// sees anything.
func TestASavedAIConnectionAndTheResidencyRuleReachAnAINodeFromStorage(t *testing.T) {
	reg := newSimRegistry(t)
	genai.SetConnections(reg.AIConnections())
	t.Cleanup(func() { genai.SetConnections(nil) })

	var calls atomic.Int32
	var auth, model atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		b, _ := io.ReadAll(r.Body)
		auth.Store(r.Header.Get("Authorization"))
		model.Store(string(b))
		_, _ = io.WriteString(w, `{"model":"served","choices":[{"message":{"content":"ok"}}]}`)
	}))
	t.Cleanup(srv.Close)

	secretStore, ok := reg.store().(storage.VHostSecretStore)
	if !ok {
		t.Fatal("the registry's store holds no secrets")
	}
	if err := secretStore.PutVHostSecret(t.Context(), storage.VHostSecret{VHost: "tenant-a", Name: "HOUSE_KEY", Value: "k-123"}); err != nil {
		t.Fatal(err)
	}
	update := func(change func(*connections.Settings)) {
		t.Helper()
		if _, err := reg.AIConnections().Update(t.Context(), "tenant-a", "ada", func(s *connections.Settings) error { change(s); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	update(func(s *connections.Settings) {
		s.Connections = []connections.Connection{
			{Name: "house", Provider: "openai_compatible", BaseURL: srv.URL, Model: "house-model", APIKey: "{{secret.HOUSE_KEY}}"},
			{Name: "hosted", Provider: "openai", Model: "gpt-5", APIKey: "{{secret.HOUSE_KEY}}"},
		}
	})
	runNode := func(connection string) error {
		msg := message.AcquireMessage()
		defer message.ReleaseMessage(msg)
		msg.SetVHost("tenant-a")
		node := &storage.WorkflowNode{ID: "ai-1", Type: "transformation", Config: map[string]any{
			"transType": "ai_prompt", "connection": connection, "prompt": "hi",
		}}
		out, _, err := reg.RunWorkflowNodeContext(t.Context(), "wf-1", node, msg)
		for _, m := range out {
			m.Release()
		}
		return err
	}
	if err := runNode("house"); err != nil {
		t.Fatal(err)
	}
	if auth.Load() != "Bearer k-123" || !strings.Contains(model.Load().(string), `"house-model"`) {
		t.Fatalf("sent %v with %v", model.Load(), auth.Load())
	}

	update(func(s *connections.Settings) { s.Residency = connections.Policy{Restricted: true} })
	var re *connections.ResidencyError
	if err := runNode("hosted"); !errors.As(err, &re) {
		t.Fatalf("a hosted provider under a self-hosted rule: err = %v", err)
	}
	if err := runNode("house"); err != nil {
		t.Fatalf("the vhost's own server under the same rule: %v", err)
	}
	if calls.Load() != 2 {
		t.Fatalf("provider calls = %d, want 2", calls.Load())
	}
}

// A workflow whose AI step can never make a call does not start, and a vhost
// it is about to move to is checked the same way (CheckStepSecrets).
func TestAnAIStepThatCannotCallStopsTheWorkflowFromStarting(t *testing.T) {
	reg := newSimRegistry(t)
	if _, err := reg.AIConnections().Update(t.Context(), "tenant-a", "ada", func(s *connections.Settings) error {
		s.Residency = connections.Policy{Restricted: true}
		s.Connections = []connections.Connection{
			{Name: "house", Provider: "ollama", Model: "m"},
			{Name: "keyed", Provider: "openai_compatible", BaseURL: "http://vllm:8000/v1", APIKey: "{{secret.NOT_THERE}}"},
			{Name: "hosted", Provider: "openai", APIKey: "{{secret.NOT_THERE}}"},
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for connection, want := range map[string]string{
		"house": "", "gone": `no saved AI connection named "gone"`, "keyed": "NOT_THERE", "hosted": "data residency",
	} {
		err := reg.CheckStepSecrets(t.Context(), storage.Workflow{ID: "w", VHost: "tenant-a", Nodes: []storage.WorkflowNode{
			{ID: "ask", Type: "transformation", Config: map[string]any{"transType": "ai_prompt", "connection": connection}},
		}})
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: err = %v, want %q", connection, err, want)
		}
	}
}

// The assistant set up for the whole server belongs to no vhost, so it asks
// before it sends a workflow's data to its provider.
func TestCheckAIProviderKeepsTheWorkflowsVHostRule(t *testing.T) {
	reg := newSimRegistry(t)
	store, ok := reg.store().(storage.Storage)
	if !ok {
		t.Fatal("the registry's store is not a whole one")
	}
	for id, vhost := range map[string]string{"ruled": "tenant-a", "free": "tenant-b"} {
		if err := store.CreateWorkflow(t.Context(), storage.Workflow{ID: id, Name: id, VHost: vhost}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := reg.AIConnections().Update(t.Context(), "tenant-a", "ada", func(s *connections.Settings) error {
		s.Residency.Restricted = true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		workflow, kind string
		allowed        bool
	}{{"ruled", "openai", false}, {"ruled", "ollama", true}, {"free", "openai", true}, {"unknown", "openai", true}} {
		if err := reg.CheckAIProvider(t.Context(), c.workflow, c.kind); (err == nil) != c.allowed {
			t.Errorf("%s to %s: err = %v, want allowed = %v", c.workflow, c.kind, err, c.allowed)
		}
	}
}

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
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/gsoultan/hermod/internal/api/handlers"
	"github.com/gsoultan/hermod/internal/engine/registry"
	"github.com/gsoultan/hermod/internal/storage"
)

// haltScopeStorage keeps each workflow's pause beside it, as the real
// backends do. The pauses live apart from the workflow map, which the
// registry's own background loops read without a lock.
type haltScopeStorage struct {
	operatorStore
	mu    *sync.Mutex
	halts map[string]*storage.WorkflowHalt
}

func (s haltScopeStorage) SetWorkflowHalt(_ context.Context, id string, h *storage.WorkflowHalt) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.halts[id] = h
	return nil
}

func (s haltScopeStorage) GetWorkflow(ctx context.Context, id string) (storage.Workflow, error) {
	wf, err := s.operatorStore.GetWorkflow(ctx, id)
	s.mu.Lock()
	defer s.mu.Unlock()
	if h, ok := s.halts[id]; ok {
		wf.Halt = h
	}
	return wf, err
}

func (s haltScopeStorage) decision(id string) *storage.HaltDecision {
	s.mu.Lock()
	defer s.mu.Unlock()
	if h := s.halts[id]; h != nil {
		return h.Decision
	}
	return nil
}

func haltMux(t *testing.T) (*http.ServeMux, haltScopeStorage) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "db_config.yaml"),
		[]byte("type: sqlite\nconn: \"file::memory:\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HERMOD_CONFIG_DIR", dir)
	store := &vhostScopeStorage{mockWorkspaceStorage: newMockWorkspaceStorage()}
	store.workflows["wf-orders"] = storage.Workflow{
		ID: "wf-orders", Name: "Orders", VHost: "ops", OnFailure: storage.OnFailurePause,
	}
	wrapped := haltScopeStorage{operatorStore{store}, &sync.Mutex{}, map[string]*storage.WorkflowHalt{
		"wf-orders": {ID: "h-1", Error: "customer 42 does not exist yet", Editable: true},
	}}
	reg := registry.NewRegistry(wrapped)
	t.Cleanup(reg.Close)
	mux := http.NewServeMux()
	NewWorkflowHandler(&handlers.Handler{Storage: wrapped, LogStorage: wrapped, Registry: reg}).RegisterWorkflowRoutes(mux)
	return mux, wrapped
}

func answer(t *testing.T, mux *http.ServeMux, user *storage.User, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/workflows/wf-orders/halt/resolve", strings.NewReader(body))
	req = req.WithContext(context.WithValue(req.Context(), handlers.UserContextKey, user))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

var opsOperator = &storage.User{ID: "u-op", Username: "dana", Role: storage.RoleOperator, VHosts: []string{"ops"}}

// An Operator answers a pause the way they turn a flow on: the answer is kept
// for the process running the workflow, with who gave it.
func TestAnOperatorAnswersAPause(t *testing.T) {
	mux, store := haltMux(t)
	rec := answer(t, mux, opsOperator, `{"halt_id":"h-1","action":"retry","payload":"{\"customer_id\":43}"}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("answered %d, want 202: %s", rec.Code, rec.Body.String())
	}
	d := store.decision("wf-orders")
	if d == nil || d.Action != storage.HaltRetry || !d.Edited || d.Payload != `{"customer_id":43}` || d.By != "dana" {
		t.Fatalf("kept %+v", d)
	}
}

// The answers a pause can be refused with, and what each one is answered.
func TestAPauseAnswerIsRefusedWhenItCannotApply(t *testing.T) {
	cases := []struct {
		name string
		user *storage.User
		body string
		want int
	}{
		{"another vhost", &storage.User{ID: "u-2", Role: storage.RoleOperator, VHosts: []string{"sales"}}, `{"halt_id":"h-1","action":"skip"}`, http.StatusForbidden},
		{"a viewer", &storage.User{ID: "u-3", Role: storage.RoleViewer, VHosts: []string{"ops"}}, `{"halt_id":"h-1","action":"skip"}`, http.StatusForbidden},
		{"an unknown action", opsOperator, `{"halt_id":"h-1","action":"ignore"}`, http.StatusBadRequest},
		{"a payload that is not JSON", opsOperator, `{"halt_id":"h-1","action":"retry","payload":"{not json"}`, http.StatusBadRequest},
		{"a payload on a skip", opsOperator, `{"halt_id":"h-1","action":"skip","payload":"{\"a\":1}"}`, http.StatusBadRequest},
		{"a pause that is over", opsOperator, `{"halt_id":"h-0","action":"skip"}`, http.StatusConflict},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			mux, store := haltMux(t)
			if rec := answer(t, mux, c.user, c.body); rec.Code != c.want {
				t.Fatalf("answered %d, want %d: %s", rec.Code, c.want, rec.Body.String())
			}
			if d := store.decision("wf-orders"); d != nil {
				t.Errorf("a refused answer was kept: %+v", d)
			}
		})
	}
}

// A second answer to the same pause is a conflict, not a second skip.
func TestASecondAnswerIsAConflict(t *testing.T) {
	mux, _ := haltMux(t)
	if rec := answer(t, mux, opsOperator, `{"halt_id":"h-1","action":"skip"}`); rec.Code != http.StatusAccepted {
		t.Fatalf("first answer %d", rec.Code)
	}
	if rec := answer(t, mux, opsOperator, `{"halt_id":"h-1","action":"retry"}`); rec.Code != http.StatusConflict {
		t.Fatalf("second answer %d, want 409", rec.Code)
	}
}

// A saved failure choice must be one the engine knows, and the older
// dead-letter switch is kept in step with it, so a client that still reads
// the switch sees what the workflow does.
func TestAFailureChoiceIsCheckedAndKeepsTheDeadLetterSwitchInStep(t *testing.T) {
	cases := []struct {
		in       storage.Workflow
		wantDL   bool
		wantFail string
		wantErr  bool
	}{
		{storage.Workflow{OnFailure: storage.OnFailurePause}, true, storage.OnFailurePause, false},
		{storage.Workflow{OnFailure: storage.OnFailureLeaveOnSource, DeadLetters: true}, false, storage.OnFailureLeaveOnSource, false},
		{storage.Workflow{OnFailure: storage.OnFailureDeadLetter}, true, storage.OnFailureDeadLetter, false},
		// The plural the API has always accepted elsewhere for the same choice.
		{storage.Workflow{OnFailure: "dead_letters"}, true, storage.OnFailureDeadLetter, false},
		// A client that only knows the switch keeps working.
		{storage.Workflow{DeadLetters: true}, true, "", false},
		{storage.Workflow{OnFailure: "stop"}, false, "", true},
	}
	for _, c := range cases {
		wf := c.in
		err := settleFailureChoice(&wf)
		if (err != nil) != c.wantErr {
			t.Errorf("on_failure=%q: err = %v, want error %v", c.in.OnFailure, err, c.wantErr)
			continue
		}
		if c.wantErr {
			continue
		}
		if wf.DeadLetters != c.wantDL || wf.OnFailure != c.wantFail {
			t.Errorf("on_failure=%q: got on_failure=%q dead_letters=%v, want %q %v", c.in.OnFailure, wf.OnFailure, wf.DeadLetters, c.wantFail, c.wantDL)
		}
	}
}

// A list says a workflow is paused, and carries the answer a worker needs,
// without the held message's payload, which can be a megabyte per workflow.
func TestAListOfWorkflowsLeavesOutThePausedPayload(t *testing.T) {
	wfs := withoutHaltPayloads([]storage.Workflow{
		{ID: "a", Halt: &storage.WorkflowHalt{ID: "h-1", Payload: `{"big":true}`, Decision: &storage.HaltDecision{Action: storage.HaltRetry}}},
		{ID: "b"},
	})
	if h := wfs[0].Halt; h == nil || h.Payload != "" || h.ID != "h-1" || h.Decision == nil {
		t.Fatalf("listed %+v", h)
	}
}

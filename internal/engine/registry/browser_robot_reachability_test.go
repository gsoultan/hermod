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
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/browser"
	"github.com/gsoultan/hermod/pkg/infra/evaluator"
)

// erpSite is a website without an API: a sign-in, and a form that saves an
// order and shows its number.
type erpSite struct {
	mu     sync.Mutex
	orders []string
}

func (s *erpSite) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	page := func(body string) { _, _ = w.Write([]byte("<!doctype html><title>ERP</title>" + body)) }
	session, _ := r.Cookie("session")
	switch {
	case r.URL.Path == "/login" && r.Method == http.MethodPost:
		if r.PostForm.Get("password") != "pa55-typed" {
			page("<p id=error>Wrong password</p>")
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "session", Value: "ok"})
		http.Redirect(w, r, "/new", http.StatusSeeOther)
	case session == nil:
		page(`<form method=post action=/login><input name=user><input id=password name=password type=password><button id=in>Sign in</button></form>`)
	case r.URL.Path == "/save" && r.Method == http.MethodPost:
		s.mu.Lock()
		s.orders = append(s.orders, r.PostForm.Get("customer"))
		s.mu.Unlock()
		page("<p>Saved as <b id=number>SO-77</b></p>")
	default:
		page(`<form method=post action=/save><label>Customer <input name=customer></label><button id=save>Save</button></form>`)
	}
}

func (s *erpSite) saved() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.orders...)
}

// A robot as the editor saves it, with the password typed in, from the
// database to what the sink receives: saving moves the password into the
// vhost's secrets, the run is held until someone approves it, and then the
// website gets one order and the record its number.
func TestAStoredBrowserRobotSavesAnOrderOnceApproved(t *testing.T) {
	if err := browser.NewLauncher(os.Getenv).Available(); err != nil {
		t.Skipf("no browser: %v", err)
	}
	t.Cleanup(func() { evaluator.SetSecretSource(nil) })
	site := &erpSite{}
	srv := httptest.NewServer(site)
	t.Cleanup(srv.Close)
	out := &pipeSink{name: "out"}
	reg := manualRunRegistry(t, out)
	store := reg.GetStorage()

	if err := store.CreateWorkflow(t.Context(), storage.Workflow{
		ID: "wf-robot", Name: "wf-robot", VHost: "finance",
		Nodes: []storage.WorkflowNode{
			{ID: "src", Type: "source", RefID: "src-1"},
			{ID: "robot", Type: "browser_robot", Config: map[string]any{
				"label": "Enter the order", "allowedHosts": []any{"127.0.0.1"}, "startUrl": srv.URL + "/new",
				"steps": []any{
					map[string]any{"action": "fill", "selector": "#password", "value": "pa55-typed"},
					map[string]any{"action": "click", "selector": "#in"},
					map[string]any{"action": "fill", "selector": "input[name=customer]", "value": "{{.customer}}"},
					map[string]any{"action": "click", "selector": "#save", "submit": true},
					map[string]any{"action": "read", "selector": "#number", "as": "order_number"},
				},
			}},
			{ID: "out", Type: "sink", RefID: "snk-1"},
		},
		Edges: []storage.WorkflowEdge{
			{ID: "e1", SourceID: "src", TargetID: "robot"},
			{ID: "e2", SourceID: "robot", TargetID: "out", Config: map[string]any{"label": "done"}},
		},
	}); err != nil {
		t.Fatal(err)
	}
	wf, err := store.GetWorkflow(t.Context(), "wf-robot")
	if err != nil {
		t.Fatal(err)
	}
	if raw, _ := json.Marshal(wf.Nodes); strings.Contains(string(raw), "pa55-typed") {
		t.Errorf("the saved workflow holds the password: %s", raw)
	}

	in := inputMessage(map[string]any{"customer": "Acme"})
	defer in.Release()
	res, err := reg.RunWorkflowOnce(t.Context(), wf, in, "")
	if err != nil || res.Status != RunWaiting {
		t.Fatalf("status = %q, err = %v, steps = %+v", res.Status, err, res.Steps)
	}
	if got := site.saved(); len(got) != 0 || out.count() != 0 {
		t.Fatalf("before the approval the website has %v and the sink %d records", got, out.count())
	}
	approvals, _, err := store.ListApprovals(t.Context(), storage.ApprovalFilter{WorkflowID: wf.ID})
	if err != nil || len(approvals) != 1 {
		t.Fatalf("approvals = %v, err = %v", approvals, err)
	}
	if raw, _ := json.Marshal(approvals); strings.Contains(string(raw), "pa55-typed") || !strings.Contains(string(raw), "data:image/jpeg") {
		t.Errorf("the approval holds the password or no picture")
	}

	if err := reg.ResumeApproval(t.Context(), approvals[0], "approved"); err != nil {
		t.Fatal(err)
	}
	if got := site.saved(); len(got) != 1 || got[0] != "Acme" {
		t.Errorf("the website has %v", got)
	}
	raw, _ := json.Marshal(out.received())
	if !strings.Contains(string(raw), `"order_number":"SO-77"`) || strings.Contains(string(raw), "pa55-typed") || strings.Contains(string(raw), "data:image") {
		t.Errorf("the sink received %s", raw)
	}

	trace, err := store.GetMessageTrace(t.Context(), wf.ID, res.RunID)
	if err != nil {
		t.Fatal(err)
	}
	var pictures []int
	for _, s := range trace.Steps {
		if s.NodeID == "robot" {
			pictures = append(pictures, len(s.Pictures))
		}
	}
	// The start page and three steps, then the button it waits at; the start
	// page and five steps after the approval.
	if len(pictures) != 2 || pictures[0] != 5 || pictures[1] != 6 {
		t.Errorf("the run history has %v pictures", pictures)
	}
}

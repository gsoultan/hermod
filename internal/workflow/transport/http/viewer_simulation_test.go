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
	"os"
	"path/filepath"
	"testing"

	"github.com/gsoultan/hermod/internal/api/handlers"
	"github.com/gsoultan/hermod/internal/storage"
)

// setUpStorage is a system past first-run setup: it has a user, so the role
// checks that first-run waives are in force.
type setUpStorage struct{ *vhostScopeStorage }

func (setUpStorage) ListUsers(context.Context, storage.CommonFilter) ([]storage.User, int, error) {
	return []storage.User{{ID: "u-admin", Role: storage.RoleAdministrator}}, 1, nil
}

func setUpMux(t *testing.T) (*http.ServeMux, *vhostScopeStorage) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "db_config.yaml"), []byte("type: sqlite\nconn: \"file::memory:\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HERMOD_CONFIG_DIR", dir)
	store := &vhostScopeStorage{mockWorkspaceStorage: newMockWorkspaceStorage()}
	store.workflows["wf-sales"] = storage.Workflow{ID: "wf-sales", Name: "Sales orders", VHost: "sales"}
	mux := http.NewServeMux()
	NewWorkflowHandler(&handlers.Handler{Storage: setUpStorage{store}}).RegisterWorkflowRoutes(mux)
	return mux, store
}

// A Viewer reads a workflow's details page, which offers Run simulation, and
// the server refused it: simulating was an Editor action. A Viewer may now
// simulate a saved workflow by id. The flow is the one stored, never one the
// request supplies, so a Viewer cannot run a graph of their own against the
// connections; that door, POST /api/workflows/test, stays an Editor's.
func TestAViewerMaySimulateASavedWorkflowOfTheirVHost(t *testing.T) {
	viewer := &storage.User{ID: "u-v", Role: storage.RoleViewer, VHosts: []string{"sales"}}

	t.Run("by id", func(t *testing.T) {
		mux, store := setUpMux(t)
		code, body := vhostScopeCall(t, mux, viewer, http.MethodPost, "/api/workflows/wf-sales/test", `{"message":{}}`)
		// The handler reaching past its checks is what this mux reports as 0:
		// it has no registry to simulate with.
		if code == http.StatusForbidden || code == http.StatusUnauthorized {
			t.Errorf("a Viewer of sales was refused a simulation of a sales workflow: %d %.200s", code, body)
		}
		if len(store.writes) != 0 {
			t.Errorf("a simulation wrote to the workflow: %v", store.writes)
		}
	})

	t.Run("a graph of their own", func(t *testing.T) {
		mux, _ := setUpMux(t)
		code, body := vhostScopeCall(t, mux, viewer, http.MethodPost, "/api/workflows/test",
			`{"workflow":{"vhost":"sales","nodes":[],"edges":[]},"message":{}}`)
		if code != http.StatusForbidden {
			t.Errorf("a Viewer was answered %d simulating a graph the request supplied, want 403: %.200s", code, body)
		}
	})

	t.Run("another vhost", func(t *testing.T) {
		mux, _ := setUpMux(t)
		viewerOfOps := &storage.User{ID: "u-o", Role: storage.RoleViewer, VHosts: []string{"ops"}}
		code, body := vhostScopeCall(t, mux, viewerOfOps, http.MethodPost, "/api/workflows/wf-sales/test", `{"message":{}}`)
		if code != http.StatusForbidden {
			t.Errorf("a Viewer of ops was answered %d simulating a sales workflow, want 403: %.200s", code, body)
		}
	})
}

// The details page seeds each source with its own sample, as the editor does.
// The by-id route took one message for every source, so a two-source flow was
// simulated with one branch's data on both. Only the stored flow's source
// nodes are seeded, whatever the request names.
func TestSimulationInputSeedsEachSavedSourceWithItsOwnSample(t *testing.T) {
	nodes := []storage.WorkflowNode{
		{ID: "orders", Type: "source"},
		{ID: "refunds", Type: "source"},
		{ID: "map", Type: "transformation"},
	}
	req := simulationRequest{Messages: map[string]map[string]any{
		"orders":  {"kind": "order"},
		"refunds": {"kind": "refund"},
		"map":     {"kind": "planted"},
		"ghost":   {"kind": "planted"},
	}}

	in, release := req.input(nodes)
	defer release()

	if in.Message != nil {
		t.Error("a request naming per-source samples and no shared message seeded every other source with an empty one")
	}
	if len(in.PerSource) != 2 {
		t.Fatalf("seeded %d node(s), want the 2 sources", len(in.PerSource))
	}
	for id, want := range map[string]string{"orders": "order", "refunds": "refund"} {
		if got := in.PerSource[id].Data()["kind"]; got != want {
			t.Errorf("%s was seeded with kind=%v, want %s", id, got, want)
		}
	}
}

// A request with only a shared message seeds every source with it, which is
// what hermodctl and the API's existing callers send.
func TestSimulationInputWithOneMessageSeedsEverySource(t *testing.T) {
	req := simulationRequest{Message: map[string]any{"id": 1}}
	in, release := req.input([]storage.WorkflowNode{{ID: "s", Type: "source"}})
	defer release()
	if in.Message == nil || in.Message.Data()["id"] == nil {
		t.Errorf("the shared message was not seeded: %v", in.Message)
	}
	if len(in.PerSource) != 0 {
		t.Errorf("PerSource = %v, want none", in.PerSource)
	}
}

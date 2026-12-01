// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

// Package http is the REST surface of Activity › Errors: the problems
// (messages failing at one step of one workflow, for one cause) across every
// workflow the caller may see, and marking one fixed.
package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/api/handlers"
	"github.com/gsoultan/hermod/internal/engine/registry"
	"github.com/gsoultan/hermod/internal/storage"
)

// Handler serves the workflow error routes.
type Handler struct {
	*handlers.Handler
	now func() time.Time
}

// NewHandler wraps the shared API handler.
func NewHandler(h *handlers.Handler) *Handler {
	return &Handler{Handler: h, now: time.Now}
}

// RegisterRoutes mounts the routes. Reading needs any role on the problem's
// vhost; marking one fixed needs Editor.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/workflow-errors", h.List)
	mux.Handle("POST /api/workflow-errors/{id}/fix", h.EditorOnly(h.Fix))
}

// row is a problem as the page shows it: named, with its workflow's state and
// its diagnosis laid out.
type row struct {
	storage.WorkflowError
	Diagnosis      *hermod.Diagnosis `json:"diagnosis,omitempty"`
	WorkflowName   string            `json:"workflow_name"`
	StepName       string            `json:"step_name"`
	WorkflowActive bool              `json:"workflow_active"`
	WorkflowStatus string            `json:"workflow_status,omitempty"`
}

// defaultDays is how far back the list reaches unless asked otherwise.
const defaultDays = 7

// List returns the problems: open ones (?status=open, the default) or every
// one (?status=all), that failed in the last ?days (default 7).
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	es, ok := h.store(w)
	if !ok {
		return
	}
	vhosts, ok := h.scope(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	days := defaultDays
	if v := q.Get("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 30 {
			h.JsonError(w, "days must be between 1 and 30", http.StatusBadRequest)
			return
		}
		days = n
	}
	f := storage.WorkflowErrorFilter{
		VHosts: vhosts, Open: q.Get("status") != "all", WorkflowID: q.Get("workflow_id"),
		Since: h.now().Add(-time.Duration(days) * 24 * time.Hour),
	}
	list, err := es.ListWorkflowErrors(r.Context(), f)
	if err != nil {
		h.JsonError(w, "Failed to list workflow errors", http.StatusInternalServerError)
		return
	}
	rows := h.named(r.Context(), list)
	open := 0
	for _, e := range rows {
		if e.FixedAt.IsZero() {
			open++
		}
	}
	writeJSON(w, map[string]any{"data": rows, "open": open})
}

// Fix marks one problem fixed. A failure after it opens a new incident.
func (h *Handler) Fix(w http.ResponseWriter, r *http.Request) {
	es, ok := h.store(w)
	if !ok {
		return
	}
	id := r.PathValue("id")
	e, err := es.GetWorkflowError(r.Context(), id)
	if err == nil && !h.mayAccess(r, e) {
		err = storage.ErrNotFound // another vhost's is not disclosed
	}
	if err == nil {
		err = es.FixWorkflowError(r.Context(), id, username(r), h.now())
	}
	switch {
	case errors.Is(err, storage.ErrNotFound):
		h.JsonError(w, "Workflow error not found", http.StatusNotFound)
	case err != nil:
		h.JsonError(w, "Failed to mark the workflow error fixed", http.StatusInternalServerError)
	default:
		writeJSON(w, map[string]any{"ok": true})
	}
}

func (h *Handler) store(w http.ResponseWriter) (storage.WorkflowErrorStore, bool) {
	es, ok := h.Storage.(storage.WorkflowErrorStore)
	if !ok {
		h.JsonError(w, storage.ErrWorkflowErrorsUnsupported.Error(), http.StatusNotImplemented)
	}
	return es, ok
}

// scope is the vhosts the caller may see, or nil for all of them, narrowed to
// the vhost the request names. It writes a 403 for a vhost the caller may not
// see.
func (h *Handler) scope(w http.ResponseWriter, r *http.Request) ([]string, bool) {
	role, vhosts := h.GetRoleAndVHosts(r)
	all := role == storage.RoleAdministrator || slices.Contains(vhosts, "*")
	if v := r.URL.Query().Get("vhost"); v != "" && v != "all" {
		if !all && !h.HasVHostAccess(v, vhosts) {
			h.JsonError(w, "Forbidden: no access to vhost "+v, http.StatusForbidden)
			return nil, false
		}
		return []string{v}, true
	}
	if all {
		return nil, true
	}
	return append([]string{}, vhosts...), true
}

func (h *Handler) mayAccess(r *http.Request, e storage.WorkflowError) bool {
	role, vhosts := h.GetRoleAndVHosts(r)
	return role == storage.RoleAdministrator || h.HasVHostAccess(e.VHost, vhosts)
}

// named reads each workflow once, for its name, its steps' names and whether
// it is running. A problem whose workflow was deleted keeps its ids.
func (h *Handler) named(ctx context.Context, list []storage.WorkflowError) []row {
	wfs := map[string]*storage.Workflow{}
	out := make([]row, len(list))
	for i, e := range list {
		wf, seen := wfs[e.WorkflowID]
		if !seen {
			if found, err := h.Storage.GetWorkflow(ctx, e.WorkflowID); err == nil {
				wf = &found
			}
			wfs[e.WorkflowID] = wf
		}
		rw := row{WorkflowError: e, WorkflowName: e.WorkflowID, StepName: registry.StepName(storage.Workflow{}, e.NodeID, e.SinkID)}
		if wf != nil {
			rw.WorkflowName, rw.WorkflowActive, rw.WorkflowStatus = wf.Name, wf.Active, wf.Status
			rw.StepName = registry.StepName(*wf, e.NodeID, e.SinkID)
		}
		if e.Kind == storage.WorkflowErrorStopped {
			rw.StepName = "Workflow"
		}
		if e.Diagnosis != "" {
			var d hermod.Diagnosis
			if json.Unmarshal([]byte(e.Diagnosis), &d) == nil {
				rw.Diagnosis = &d
			}
		}
		rw.WorkflowError.Diagnosis = ""
		out[i] = rw
	}
	return out
}

func username(r *http.Request) string {
	if u, ok := r.Context().Value(handlers.UserContextKey).(*storage.User); ok && u != nil {
		return u.Username
	}
	return ""
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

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
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/gsoultan/hermod/internal/api/handlers"
	"github.com/gsoultan/hermod/internal/engine/registry"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/internal/workflow/vhostmove"
)

func (h *WorkflowHandler) vhostPlanner() vhostmove.Planner {
	p := vhostmove.Planner{Store: h.Storage}
	if h.Registry != nil {
		p.Secrets = h.Registry
	}
	// A backend that holds vhost secrets lets the move carry them.
	if vault, ok := h.Storage.(storage.VHostSecretStore); ok {
		p.Vault = vault
	}
	return p
}

func (h *WorkflowHandler) vhostMover(ctx context.Context) vhostmove.Mover {
	m := vhostmove.Mover{Store: h.Storage, Updater: h.Storage, NewID: func() string { return uuid.New().String() }}
	if vault, ok := h.Storage.(storage.VHostSecretStore); ok {
		m.Vault = vault
	}
	if user, _ := ctx.Value(handlers.UserContextKey).(*storage.User); user != nil {
		m.Actor = user.Username
	}
	if h.Registry != nil {
		// The registry drops its cached copy of a connection it updates.
		m.Updater = h.Registry
		m.ClosePools = h.Registry.CloseSourcePools
		m.ForgetSecret = h.Registry.InvalidateVHostSecret
	}
	return m
}

// moveRefused is a move the plan refuses: the reason, and the plan, so the
// editor can list each problem rather than show one long message.
type moveRefused struct {
	plan vhostmove.Plan
}

func (e *moveRefused) Error() string {
	names := make([]string, 0, len(e.plan.Problems))
	for _, p := range e.plan.Problems {
		names = append(names, cmp.Or(p.Subject, p.Message))
	}
	return fmt.Sprintf("cannot move this workflow to vhost %s yet: %s", e.plan.To, strings.Join(names, ", "))
}

// writeMoveError answers a failed move: a refusal with its plan, anything
// else as a plain error.
func (h *WorkflowHandler) writeMoveError(w http.ResponseWriter, err error, status int) {
	var refused *moveRefused
	if !errors.As(err, &refused) {
		h.JsonError(w, err.Error(), status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(struct {
		Error     string         `json:"error"`
		VHostMove vhostmove.Plan `json:"vhost_move"`
	}{refused.Error(), refused.plan})
}

// keepSecrets reads ?keep_secrets=A,B: the secrets whose old copy the person
// asked to keep. A name that is not a valid secret name is dropped.
func keepSecrets(r *http.Request) []string {
	var out []string
	for name := range strings.SplitSeq(r.URL.Query().Get("keep_secrets"), ",") {
		if name = strings.TrimSpace(name); storage.ValidVHostSecretName(name) {
			out = append(out, name)
		}
	}
	return out
}

// startVHostMove plans and carries out, up to the save, the move of wf's
// connections out of vhost from. It returns wf pointed at its connections in
// the new vhost, and an HTTP status for a refusal.
func (h *WorkflowHandler) startVHostMove(ctx context.Context, wf storage.Workflow, from string, keep []string) (storage.Workflow, *vhostmove.Done, int, error) {
	plan, err := h.vhostPlanner().Plan(ctx, wf, from)
	if err != nil {
		return wf, nil, http.StatusInternalServerError, fmt.Errorf("cannot plan the move to vhost %s: %w", wf.VHost, err)
	}
	if len(plan.Problems) > 0 {
		return wf, nil, http.StatusBadRequest, &moveRefused{plan: plan}
	}
	plan.KeepOld(keep)
	moved, done, err := h.vhostMover(ctx).Apply(ctx, plan, wf)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, vhostmove.ErrProblems) {
			status = http.StatusBadRequest
		}
		return wf, nil, status, fmt.Errorf("cannot move the workflow's connections: %w", err)
	}
	return moved, done, 0, nil
}

// PlanVHostMove answers what saving the workflow under another vhost would do
// to its connections, without doing it. The body carries the editor's
// unsaved steps, which may name connections the stored workflow does not.
func (h *WorkflowHandler) PlanVHostMove(w http.ResponseWriter, r *http.Request) {
	var req struct {
		VHost string                 `json:"vhost"`
		Nodes []storage.WorkflowNode `json:"nodes"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20)).Decode(&req); err != nil {
		h.JsonError(w, "Invalid request: "+err.Error(), http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(req.VHost) == "" || req.VHost == "all" {
		h.JsonError(w, "Choose the vhost the workflow moves to", http.StatusBadRequest)
		return
	}
	if !h.MayUseVHost(r, req.VHost) {
		h.JsonError(w, "Forbidden: you do not have access to vhost "+req.VHost, http.StatusForbidden)
		return
	}
	stored, err := h.Storage.GetWorkflow(r.Context(), r.PathValue("id"))
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			h.JsonError(w, "Workflow not found", http.StatusNotFound)
			return
		}
		h.JsonError(w, "Failed to read workflow: "+err.Error(), http.StatusInternalServerError)
		return
	}
	draft := stored
	draft.VHost = req.VHost
	if req.Nodes != nil {
		draft.Nodes = req.Nodes
	}
	plan, err := h.vhostPlanner().Plan(r.Context(), draft, stored.VHost)
	if err != nil {
		h.JsonError(w, "Cannot plan the move: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(plan)
}

// ConnectionUsage answers, for the Connections page, how many workflows in
// any vhost use each connection the caller can see, and which connections of
// other vhosts the asked vhost's workflows use.
func (h *WorkflowHandler) ConnectionUsage(w http.ResponseWriter, r *http.Request) {
	vhost := r.URL.Query().Get("vhost")
	if vhost != "" && vhost != "all" && !h.MayUseVHost(r, vhost) {
		h.JsonError(w, "Forbidden: you do not have access to vhost "+vhost, http.StatusForbidden)
		return
	}
	role, vhosts := h.GetRoleAndVHosts(r)
	visible := func(v string) bool {
		return role == "" || role == storage.RoleAdministrator || h.HasVHostAccess(v, vhosts)
	}
	u, err := vhostmove.ConnectionUsage(r.Context(), h.Storage, vhost, visible)
	if err != nil {
		h.JsonError(w, "Failed to count connection usage: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(u)
}

var _ vhostmove.Secrets = (*registry.Registry)(nil)
var _ vhostmove.Updater = (*registry.Registry)(nil)

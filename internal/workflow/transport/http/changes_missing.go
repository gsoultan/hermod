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
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gsoultan/hermod/internal/engine/registry"
)

// GetChangesMissing answers the gap the workflow's source reported and
// nobody has resolved, or 204 when there is none.
func (h *WorkflowHandler) GetChangesMissing(w http.ResponseWriter, r *http.Request) {
	gap, err := h.Registry.ChangesMissing(r.Context(), r.PathValue("id"))
	if err != nil {
		h.JsonError(w, "Failed to read the missing changes", http.StatusInternalServerError)
		return
	}
	if gap == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(gap)
}

// ResolveChangesMissing is a person's choice after changes went missing:
// "continue" accepts the gap and reads on from the oldest change kept;
// "reread" does the same and then re-reads the table, so the destination
// is complete again. Either restarts the workflow.
func (h *WorkflowHandler) ResolveChangesMissing(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Choice string `json:"choice"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || (req.Choice != "continue" && req.Choice != "reread") {
		h.JsonError(w, `choice must be "continue" or "reread"`, http.StatusBadRequest)
		return
	}
	id := r.PathValue("id")
	wf, err := h.Storage.GetWorkflow(r.Context(), id)
	if err != nil {
		h.JsonError(w, "Workflow not found", http.StatusNotFound)
		return
	}
	gap, err := h.Registry.AcceptChangesMissing(r.Context(), id)
	switch {
	case errors.Is(err, registry.ErrNoChangesMissing):
		h.JsonError(w, err.Error(), http.StatusConflict)
		return
	case err != nil:
		h.JsonError(w, "Failed to resolve the missing changes: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// The source reads the accepted position when it starts. StopEngine would
	// also switch the flow off in storage, so it stayed off after the restart.
	_ = h.Registry.StopEngineWithoutUpdate(r.Context(), id)
	if wf.Active {
		if err := h.Registry.StartWorkflow(id, wf); err != nil && !strings.Contains(err.Error(), "already running") {
			h.JsonError(w, "The gap was accepted, but the flow did not start again: "+err.Error(), http.StatusInternalServerError)
			return
		}
	}
	if req.Choice == "reread" && wf.Active {
		go h.reread(context.WithoutCancel(r.Context()), gap.SourceID, gap.Table)
	}
	h.RecordAuditLog(r, "WARN", "Resolved missing changes in "+wf.Name+" by "+req.Choice, "CHANGES_MISSING_"+strings.ToUpper(req.Choice), wf.ID, "", "", nil)
	w.WriteHeader(http.StatusNoContent)
}

// reread asks the restarted source for a snapshot of the table. The engine
// starts in the background, so this tries for a while before giving up.
func (h *WorkflowHandler) reread(parent context.Context, sourceID, table string) {
	ctx, cancel := context.WithTimeout(parent, 2*time.Minute)
	defer cancel()
	var tables []string
	if table != "" {
		tables = []string{table}
	}
	for {
		err := h.Registry.TriggerSnapshot(ctx, sourceID, tables...)
		if err == nil {
			return
		}
		select {
		case <-ctx.Done():
			h.Registry.GetLogger().Error("Re-reading after missing changes failed", "source_id", sourceID, "error", err)
			return
		case <-time.After(2 * time.Second):
		}
	}
}

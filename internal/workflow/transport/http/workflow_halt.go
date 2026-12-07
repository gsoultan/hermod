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
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/gsoultan/hermod/internal/api/handlers"
	"github.com/gsoultan/hermod/internal/engine/registry"
	"github.com/gsoultan/hermod/internal/storage"
	pkgengine "github.com/gsoultan/hermod/pkg/engine"
)

// maxHaltAnswerBytes bounds an answer to a pause. The edited payload is the
// largest part, and the engine keeps at most a megabyte of it to show.
const maxHaltAnswerBytes = 2 << 20

// haltAnswer is a person's answer to a workflow paused on a failed message.
type haltAnswer struct {
	HaltID string `json:"halt_id"`
	Action string `json:"action"`
	// Payload, on a retry, is the edited payload as text. It must be JSON.
	Payload *string `json:"payload"`
}

func (a haltAnswer) decision(by string) (storage.HaltDecision, error) {
	d := storage.HaltDecision{Action: a.Action, By: by}
	if a.Payload == nil {
		return d, nil
	}
	if a.Action != storage.HaltRetry {
		return d, errors.New("only a retry can carry an edited payload")
	}
	if !json.Valid([]byte(*a.Payload)) {
		return d, errors.New("the edited payload is not valid JSON")
	}
	d.Payload, d.Edited = *a.Payload, true
	return d, nil
}

// ResolveWorkflowHalt answers the pause a workflow is in: retry the failed
// message, with an edited payload or not, or skip it into Dead Letters.
func (h *WorkflowHandler) ResolveWorkflowHalt(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var a haltAnswer
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxHaltAnswerBytes)).Decode(&a); err != nil {
		h.JsonError(w, "invalid request body: "+err.Error(), http.StatusBadRequest)
		return
	}
	d, err := a.decision(requestUsername(r))
	if err != nil {
		h.JsonError(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := h.Registry.ResolveHalt(r.Context(), id, a.HaltID, d); err != nil {
		h.JsonError(w, err.Error(), haltErrorStatus(err))
		return
	}
	h.RecordAuditLog(r, "INFO", "Answered the pause of workflow "+id+": "+a.Action, "resolve_halt", id, "", "",
		map[string]any{"halt_id": a.HaltID, "action": a.Action, "edited": d.Edited})
	w.WriteHeader(http.StatusAccepted)
}

func haltErrorStatus(err error) int {
	switch {
	case errors.Is(err, pkgengine.ErrNoSuchHalt), errors.Is(err, pkgengine.ErrHaltDecided):
		return http.StatusConflict
	case errors.Is(err, pkgengine.ErrHaltNotEditable), errors.Is(err, registry.ErrUnknownHaltAction):
		return http.StatusBadRequest
	case errors.Is(err, storage.ErrNotFound):
		return http.StatusNotFound
	}
	return http.StatusInternalServerError
}

// ReportWorkflowHalt records the pause a worker's workflow is in, or clears
// it when the body is null. Only a worker calls it.
func (h *WorkflowHandler) ReportWorkflowHalt(w http.ResponseWriter, r *http.Request) {
	hs, ok := h.Storage.(storage.WorkflowHaltStore)
	if !ok {
		h.JsonError(w, "this storage backend cannot keep a workflow's pause", http.StatusNotImplemented)
		return
	}
	var halt *storage.WorkflowHalt
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxHaltAnswerBytes)).Decode(&halt); err != nil {
		h.JsonError(w, "invalid request body: "+err.Error(), http.StatusBadRequest)
		return
	}
	if err := hs.SetWorkflowHalt(r.Context(), r.PathValue("id"), halt); err != nil {
		h.JsonError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func requestUsername(r *http.Request) string {
	if u, ok := r.Context().Value(handlers.UserContextKey).(*storage.User); ok && u != nil {
		return u.Username
	}
	return ""
}

// settleFailureChoice checks a saved workflow's failure choice and keeps the
// older dead-letter switch in step with it. "dead_letters" is taken for
// "dead_letter". A save never carries a pause: the editor sends back the
// workflow it read, pause included, and a version snapshot must not keep a
// failed message's payload.
func settleFailureChoice(wf *storage.Workflow) error {
	wf.Halt = nil
	if wf.OnFailure == "dead_letters" {
		wf.OnFailure = storage.OnFailureDeadLetter
	}
	if !storage.ValidOnFailure(wf.OnFailure) {
		return fmt.Errorf("on_failure %q is not a choice: use %q, %q or %q", wf.OnFailure,
			storage.OnFailureDeadLetter, storage.OnFailureLeaveOnSource, storage.OnFailurePause)
	}
	if wf.OnFailure != "" {
		wf.DeadLetters = wf.KeepsFailedMessages()
	}
	return nil
}

// withoutHaltPayloads drops the held message's payload from a list of
// workflows. A list needs to know a workflow is paused, and a worker needs the
// answer; the payload, up to a megabyte each, is read on the workflow's own
// page.
func withoutHaltPayloads(wfs []storage.Workflow) []storage.Workflow {
	for i := range wfs {
		if wfs[i].Halt != nil && wfs[i].Halt.Payload != "" {
			h := *wfs[i].Halt
			h.Payload = ""
			wfs[i].Halt = &h
		}
	}
	return wfs
}

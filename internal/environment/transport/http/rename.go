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

	"github.com/gsoultan/hermod/internal/environment"
	"github.com/gsoultan/hermod/internal/storage"
)

// Renames lists the vhost renames linked instances asked of this one.
func (h *Handler) Renames(w http.ResponseWriter, r *http.Request) {
	rs, err := h.svc.Renames(r.Context())
	if err != nil {
		h.writeErr(w, err)
		return
	}
	if rs == nil {
		rs = []environment.VHostRename{}
	}
	writeJSON(w, http.StatusOK, rs)
}

// ApproveRename renames the vhost a waiting rename names.
func (h *Handler) ApproveRename(w http.ResponseWriter, r *http.Request) {
	rec, err := h.svc.ApproveRename(r.Context(), r.PathValue("id"), username(r))
	if err != nil {
		h.writeErr(w, err)
		return
	}
	h.RecordAuditLog(r, "INFO", "Approved renaming vhost "+rec.From+" to "+rec.To+" asked by "+rec.FromEnv, "UPDATE", "", "vhost", "", rec)
	writeJSON(w, http.StatusOK, rec)
}

// DeclineRename refuses a waiting rename; the vhost keeps its name.
func (h *Handler) DeclineRename(w http.ResponseWriter, r *http.Request) {
	rec, err := h.svc.DeclineRename(r.Context(), r.PathValue("id"), username(r))
	if err != nil {
		h.writeErr(w, err)
		return
	}
	h.RecordAuditLog(r, "INFO", "Declined renaming vhost "+rec.From+" to "+rec.To+" asked by "+rec.FromEnv, "UPDATE", "", "vhost", "", rec)
	writeJSON(w, http.StatusOK, rec)
}

// LinkRename acts on the rename a link is waiting on there:
// {"action": ""} asks again now, "approve" or "decline" decides it from
// here when the instance there allows that.
func (h *Handler) LinkRename(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Action string `json:"action"`
	}
	if r.ContentLength != 0 && !h.DecodeJSONBody(w, r, maxSmallBody, &in, "") {
		return
	}
	id := r.PathValue("id")
	var (
		l   environment.Link
		err error
	)
	switch in.Action {
	case "":
		l, err = h.svc.RetryRename(r.Context(), id)
	case environment.RenameApprove, environment.RenameDecline:
		l, err = h.svc.DecideRename(r.Context(), id, in.Action == environment.RenameApprove, username(r))
	default:
		h.JsonError(w, `action must be "", "approve" or "decline"`, http.StatusBadRequest)
		return
	}
	if err != nil {
		h.writeErr(w, err)
		return
	}
	if in.Action != "" {
		h.RecordAuditLog(r, "INFO", "Relayed a decision ("+in.Action+") on a vhost rename to "+l.Name, "UPDATE", "", "vhost", "", l.Rename)
	}
	writeJSON(w, http.StatusOK, l)
}

// PeerRename answers a rename a linked instance asks of the vhost it sends
// into, or a decision about one it asked before.
func (h *Handler) PeerRename(w http.ResponseWriter, r *http.Request) {
	var in environment.RenameRequest
	if !h.DecodeJSONBody(w, r, maxSmallBody, &in, "") {
		return
	}
	p := peerFrom(r)
	res, err := h.svc.PeerRename(r.Context(), p, in)
	if err != nil {
		h.writeErr(w, err)
		return
	}
	if res.Status == environment.RenameDone && res.VHost == in.To && in.To != in.VHost {
		h.RecordAuditLog(r, "INFO", "Renamed vhost "+in.VHost+" to "+in.To+", following "+p.Name, "UPDATE", "", "vhost", "", res)
	}
	writeJSON(w, http.StatusOK, res)
}

func (l liveStore) UpdateVHost(ctx context.Context, v storage.VHost) error {
	st, err := l.st()
	if err != nil {
		return err
	}
	return st.UpdateVHost(ctx, v)
}

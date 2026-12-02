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
	"maps"
	"net/http"
	"slices"
	"time"

	"github.com/gsoultan/hermod/internal/storage"
	pb "github.com/gsoultan/hermod/pkg/agent/proto"
	"github.com/gsoultan/hermod/pkg/comm/source/zkteco"
)

// RecentPunches answers a ZKTeco clock's latest punches, newest first, each
// as the attendance JSON a flow receives plus when the agent read it. The hub
// keeps them in memory, so the list starts empty after a restart.
func (h *Handler) RecentPunches(w http.ResponseWriter, r *http.Request) {
	a, _, ok := h.agentAccess(w, r, false)
	if !ok {
		return
	}
	id := r.PathValue("device")
	i := slices.IndexFunc(a.Devices, func(d storage.AgentDevice) bool { return d.DeviceID == id })
	if i < 0 {
		h.JsonError(w, "the agent has no such device", http.StatusNotFound)
		return
	}
	if a.Devices[i].Kind != storage.AgentDeviceZKTeco {
		h.JsonError(w, "only a ZKTeco clock has punches", http.StatusBadRequest)
		return
	}
	recs, zone := h.hub.Recent(a.ID, id)
	writeJSON(w, http.StatusOK, map[string]any{"punches": punchViews(recs, zone)})
}

// punchViews decodes records as the Agent source would. A record that does
// not decode is shown with its reason rather than dropped.
func punchViews(recs []*pb.Record, zone string) []map[string]any {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		loc = time.UTC
	}
	out := make([]map[string]any, 0, len(recs))
	for _, rec := range recs {
		view := map[string]any{"received_at": time.Unix(0, rec.GetReceivedAtUnixNano()).UTC().Format(time.RFC3339Nano)}
		body, err := decodePunch(rec.GetRaw(), loc)
		if err != nil {
			view["decode_error"] = err.Error()
		}
		maps.Copy(view, body)
		out = append(out, view)
	}
	return out
}

func decodePunch(raw []byte, loc *time.Location) (map[string]any, error) {
	a, err := zkteco.FromAgent(raw)
	if err != nil {
		return nil, err
	}
	return a.Body(loc)
}

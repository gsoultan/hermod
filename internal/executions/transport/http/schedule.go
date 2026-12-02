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
	"net/http"
	"strings"
	"time"

	"github.com/gsoultan/hermod/pkg/comm/source/cron"
)

// nextRunsShown is how many upcoming runs a schedule reports: the next, which
// the canvas counts down to, and the one after, which says how far apart runs
// are and when a run still going will have made the schedule skip one.
const nextRunsShown = 2

// sourceSchedule is one cron source of a workflow.
type sourceSchedule struct {
	NodeID   string `json:"node_id"`
	Schedule string `json:"schedule"`
	// NextRuns are RFC 3339, in the server's time zone, which is the one the
	// source fires in.
	NextRuns []string `json:"next_runs"`
	// LastSuccessAt is the source's own record of its last successful run;
	// empty before the first. It survives restarts.
	LastSuccessAt string `json:"last_success_at,omitempty"`
	Error         string `json:"error,omitempty"`
}

// scheduleResponse is GET /api/workflows/{id}/schedule.
type scheduleResponse struct {
	Schedules []sourceSchedule `json:"schedules"`
	// Now is the server's clock, so a countdown does not depend on the
	// viewer's clock being right.
	Now string `json:"now"`
}

// GetSchedule says when each cron source of a workflow fires next. Between
// runs the canvas counts down to it instead of showing rates of 0/s.
func (h *ExecutionsHandler) GetSchedule(w http.ResponseWriter, r *http.Request) {
	wf, ok := h.loadWorkflow(w, r)
	if !ok {
		return
	}
	now := time.Now()
	resp := scheduleResponse{Schedules: []sourceSchedule{}, Now: now.Format(time.RFC3339)}
	for _, node := range wf.Nodes {
		if node.Type != "source" || node.RefID == "" {
			continue
		}
		src, err := h.Storage.GetSource(r.Context(), node.RefID)
		if err != nil || !strings.EqualFold(src.Type, "cron") {
			continue
		}
		s := sourceSchedule{NodeID: node.ID, Schedule: src.Config["schedule"], NextRuns: []string{}}
		s.LastSuccessAt = src.State[cron.StateLastSuccess]
		runs, err := cron.NextRuns(s.Schedule, now, nextRunsShown)
		if err != nil {
			s.Error = "the schedule cannot be read: " + err.Error()
		}
		for _, at := range runs {
			s.NextRuns = append(s.NextRuns, at.Format(time.RFC3339))
		}
		resp.Schedules = append(resp.Schedules, s)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

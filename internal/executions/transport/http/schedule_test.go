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
	"testing"
	"time"

	"github.com/gsoultan/hermod/internal/storage"
)

type scheduleBody struct {
	Schedules []struct {
		NodeID        string    `json:"node_id"`
		Schedule      string    `json:"schedule"`
		NextRuns      []string  `json:"next_runs"`
		LastSuccessAt string    `json:"last_success_at"`
		Error         string    `json:"error"`
		Now           time.Time `json:"-"`
	} `json:"schedules"`
	Now string `json:"now"`
}

// Between runs of a schedule the canvas counts down to the next one. Nothing
// said when that was, so the canvas showed rates of 0/s instead.
func TestScheduleListsTheNextRunsOfEachCronSource(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	if err := e.store.CreateSource(ctx, storage.Source{ID: "cron-1", Name: "every 5", Type: "cron", VHost: "team-a",
		Config: map[string]string{"schedule": "*/5 * * * *"},
		State:  map[string]string{"last_success_at": "2026-12-02T01:30:00Z"}}); err != nil {
		t.Fatal(err)
	}
	if err := e.store.CreateWorkflow(ctx, storage.Workflow{
		ID: "wf-cron", Name: "wf-cron", VHost: "team-a",
		Nodes: []storage.WorkflowNode{{ID: "tick", Type: "source", RefID: "cron-1"}, {ID: "out", Type: "sink", RefID: "snk-1"}},
		Edges: []storage.WorkflowEdge{{ID: "e1", SourceID: "tick", TargetID: "out"}},
	}); err != nil {
		t.Fatal(err)
	}

	rec := e.do(t, http.MethodGet, "/api/workflows/wf-cron/schedule", "", storage.RoleViewer, "team-a")
	if rec.Code != http.StatusOK {
		t.Fatalf("schedule: %d %s", rec.Code, rec.Body.String())
	}
	var body scheduleBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Schedules) != 1 {
		t.Fatalf("schedules = %+v, want the one cron source", body.Schedules)
	}
	s := body.Schedules[0]
	if s.NodeID != "tick" || s.Schedule != "*/5 * * * *" || s.LastSuccessAt != "2026-12-02T01:30:00Z" {
		t.Fatalf("schedule = %+v", s)
	}
	if len(s.NextRuns) != 2 {
		t.Fatalf("next runs = %v, want two", s.NextRuns)
	}
	first, err1 := time.Parse(time.RFC3339, s.NextRuns[0])
	second, err2 := time.Parse(time.RFC3339, s.NextRuns[1])
	if err1 != nil || err2 != nil || second.Sub(first) != 5*time.Minute || first.Minute()%5 != 0 {
		t.Fatalf("next runs = %v, want five minutes apart on the five", s.NextRuns)
	}
	if _, err := time.Parse(time.RFC3339, body.Now); err != nil {
		t.Fatalf("now = %q, want the server clock, so a browser clock off by minutes does not skew the countdown", body.Now)
	}
}

// A workflow fed by no schedule has none; that is not an error.
func TestScheduleOfAWorkflowWithoutACronSource(t *testing.T) {
	e := newEnv(t)
	rec := e.do(t, http.MethodGet, "/api/workflows/wf-1/schedule", "", storage.RoleViewer, "team-a")
	if rec.Code != http.StatusOK {
		t.Fatalf("schedule: %d %s", rec.Code, rec.Body.String())
	}
	var body scheduleBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || len(body.Schedules) != 0 {
		t.Fatalf("schedules = %s, want none", rec.Body.String())
	}
}

// A schedule cron cannot read is reported on its node, not as a failed request.
func TestScheduleReportsAnUnreadableSchedule(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	if err := e.store.CreateSource(ctx, storage.Source{ID: "cron-bad", Name: "bad", Type: "cron", VHost: "team-a",
		Config: map[string]string{"schedule": "whenever"}}); err != nil {
		t.Fatal(err)
	}
	if err := e.store.CreateWorkflow(ctx, storage.Workflow{
		ID: "wf-bad", Name: "wf-bad", VHost: "team-a",
		Nodes: []storage.WorkflowNode{{ID: "tick", Type: "source", RefID: "cron-bad"}},
	}); err != nil {
		t.Fatal(err)
	}
	var body scheduleBody
	rec := e.do(t, http.MethodGet, "/api/workflows/wf-bad/schedule", "", storage.RoleViewer, "team-a")
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || len(body.Schedules) != 1 || body.Schedules[0].Error == "" || len(body.Schedules[0].NextRuns) != 0 {
		t.Fatalf("schedule = %s, want the node with an error and no runs", rec.Body.String())
	}
}

// Another vhost's workflow is not served.
func TestScheduleChecksTheVHost(t *testing.T) {
	e := newEnv(t)
	if rec := e.do(t, http.MethodGet, "/api/workflows/wf-1/schedule", "", storage.RoleViewer, "team-b"); rec.Code != http.StatusForbidden {
		t.Fatalf("other vhost: %d, want 403", rec.Code)
	}
}

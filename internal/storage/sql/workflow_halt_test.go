// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package sql

import (
	"testing"
	"time"

	"github.com/gsoultan/hermod/internal/storage"
)

// The failure choice is saved with the workflow, and the pause it is in is
// kept beside it: listed and read with it, but never written by a save of
// the workflow. An editor saving a copy loaded before the pause would
// otherwise erase the pause, and the answer someone gave to it, before the
// worker read it.
func TestAWorkflowsPauseSurvivesASaveOfTheWorkflow(t *testing.T) {
	var st storage.Storage = newRotationStorage(t)
	hs, ok := st.(storage.WorkflowHaltStore)
	if !ok {
		t.Fatal("the SQL store does not implement WorkflowHaltStore")
	}
	ctx := t.Context()
	wf := storage.Workflow{ID: "wf-1", Name: "orders", VHost: "default", OnFailure: storage.OnFailurePause}
	if err := st.CreateWorkflow(ctx, wf); err != nil {
		t.Fatalf("CreateWorkflow: %v", err)
	}
	stale, err := st.GetWorkflow(ctx, "wf-1")
	if err != nil {
		t.Fatalf("GetWorkflow: %v", err)
	}
	if stale.OnFailure != storage.OnFailurePause || stale.FailureMode() != storage.OnFailurePause {
		t.Fatalf("on_failure = %q, want %q", stale.OnFailure, storage.OnFailurePause)
	}

	h := &storage.WorkflowHalt{ID: "h-1", At: time.Date(2026, 12, 7, 5, 0, 0, 0, time.UTC), SinkID: "warehouse",
		Error: `column "discount_pct" does not exist`, Attempts: 3, MessageID: "0/3A9F2C18",
		Operation: "update", Table: "orders", Payload: `{"id":48213}`, Editable: true, Rows: 1}
	if err := hs.SetWorkflowHalt(ctx, "wf-1", h); err != nil {
		t.Fatalf("SetWorkflowHalt: %v", err)
	}
	stale.Name = "orders, renamed"
	if err := st.UpdateWorkflow(ctx, stale); err != nil {
		t.Fatalf("UpdateWorkflow: %v", err)
	}

	got, err := st.GetWorkflow(ctx, "wf-1")
	if err != nil {
		t.Fatalf("GetWorkflow: %v", err)
	}
	if got.Halt == nil || got.Halt.ID != "h-1" || got.Halt.Payload != `{"id":48213}` || got.Halt.Attempts != 3 {
		t.Fatalf("halt after a save = %+v; the save erased the pause", got.Halt)
	}
	list, _, err := st.ListWorkflows(ctx, storage.CommonFilter{})
	if err != nil || len(list) != 1 || list[0].Halt == nil || list[0].OnFailure != storage.OnFailurePause {
		t.Fatalf("ListWorkflows = %+v, %v; the list shows the pause too", list, err)
	}

	if err := hs.SetWorkflowHalt(ctx, "wf-1", nil); err != nil {
		t.Fatalf("clearing: %v", err)
	}
	if got, _ := st.GetWorkflow(ctx, "wf-1"); got.Halt != nil {
		t.Fatalf("halt after clearing = %+v", got.Halt)
	}
}

// A workflow saved before the choice existed keeps doing what its
// dead-letter switch said.
func TestAWorkflowWithoutAChoiceKeepsItsDeadLetterSwitch(t *testing.T) {
	cases := []struct {
		wf   storage.Workflow
		want string
	}{
		{storage.Workflow{DeadLetters: true}, storage.OnFailureDeadLetter},
		{storage.Workflow{}, storage.OnFailureLeaveOnSource},
		{storage.Workflow{DeadLetters: true, OnFailure: storage.OnFailurePause}, storage.OnFailurePause},
	}
	for _, c := range cases {
		if got := c.wf.FailureMode(); got != c.want {
			t.Errorf("%+v: FailureMode = %q, want %q", c.wf, got, c.want)
		}
	}
}

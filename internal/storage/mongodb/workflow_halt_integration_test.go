// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

//go:build integration
// +build integration

package mongodb

import (
	"testing"
	"time"

	"github.com/gsoultan/hermod/internal/storage"
)

// The contract the SQL store keeps (internal/storage/sql/workflow_halt_test.go):
// the pause survives a save of the workflow, and the choice is saved with it.
func TestMongoWorkflowHalt(t *testing.T) {
	s, _ := newTraceMongo(t)
	hs, ok := s.(storage.WorkflowHaltStore)
	if !ok {
		t.Fatal("the MongoDB store does not implement storage.WorkflowHaltStore")
	}
	ctx := t.Context()
	if err := s.CreateWorkflow(ctx, storage.Workflow{ID: "wf-halt", Name: "orders", OnFailure: storage.OnFailurePause}); err != nil {
		t.Fatalf("CreateWorkflow: %v", err)
	}
	stale, err := s.GetWorkflow(ctx, "wf-halt")
	if err != nil || stale.OnFailure != storage.OnFailurePause {
		t.Fatalf("GetWorkflow = %+v, %v; want on_failure pause", stale, err)
	}
	h := &storage.WorkflowHalt{ID: "h-1", At: time.Date(2026, 12, 7, 5, 0, 0, 0, time.UTC), SinkID: "warehouse",
		Error: "boom", Attempts: 3, Payload: `{"id":1}`, Editable: true, Rows: 1,
		Decision: &storage.HaltDecision{Action: storage.HaltRetry, At: time.Date(2026, 12, 7, 5, 1, 0, 0, time.UTC)}}
	if err := hs.SetWorkflowHalt(ctx, "wf-halt", h); err != nil {
		t.Fatalf("SetWorkflowHalt: %v", err)
	}
	stale.Name = "renamed"
	if err := s.UpdateWorkflow(ctx, stale); err != nil {
		t.Fatalf("UpdateWorkflow: %v", err)
	}
	got, err := s.GetWorkflow(ctx, "wf-halt")
	if err != nil || got.Halt == nil || got.Halt.ID != "h-1" || got.Halt.Decision == nil || got.Halt.Decision.Action != storage.HaltRetry {
		t.Fatalf("after a save: halt = %+v, %v; the save erased the pause or its answer", got.Halt, err)
	}
	if err := hs.SetWorkflowHalt(ctx, "wf-halt", nil); err != nil {
		t.Fatalf("clearing: %v", err)
	}
	if got, _ := s.GetWorkflow(ctx, "wf-halt"); got.Halt != nil {
		t.Fatalf("halt after clearing = %+v", got.Halt)
	}
}

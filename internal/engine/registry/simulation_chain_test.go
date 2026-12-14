// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package registry

import (
	"testing"

	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/comm/message"
)

// sendThenStore is src -> send (continuing) -> stored on Written, alert on
// Failed.
func sendThenStore() storage.Workflow {
	return storage.Workflow{
		ID: "sim-chain", Name: "chain",
		Nodes: []storage.WorkflowNode{
			{ID: "src", Type: "source", RefID: "src-1"},
			{ID: "send", Type: "sink", RefID: "snk-1", Config: map[string]any{"sequential": true}},
			{ID: "stored", Type: "transformation", Config: map[string]any{"transType": "set", "column.ok": "true"}},
			{ID: "alert", Type: "transformation", Config: map[string]any{"transType": "set", "column.alerted": "true"}},
			{ID: "end", Type: "sink", RefID: "snk-1"},
		},
		Edges: []storage.WorkflowEdge{
			{ID: "e1", SourceID: "src", TargetID: "send"},
			{ID: "e2", SourceID: "send", TargetID: "stored", SourceHandle: "success"},
			{ID: "e3", SourceID: "send", TargetID: "alert", SourceHandle: "error"},
			{ID: "e4", SourceID: "stored", TargetID: "end"},
			{ID: "e5", SourceID: "alert", TargetID: "end"},
		},
	}
}

func simulate(t *testing.T, in SimulationInput) map[string]WorkflowStepResult {
	t.Helper()
	reg := newSimRegistry(t)
	msg := message.AcquireMessage()
	t.Cleanup(msg.Release)
	msg.SetID("sim-1")
	msg.SetAfter([]byte(`{"order":"A-1"}`))
	in.Message = msg
	steps, err := reg.SimulateWorkflow(t.Context(), sendThenStore(), in)
	if err != nil {
		t.Fatalf("SimulateWorkflow: %v", err)
	}
	byID := map[string]WorkflowStepResult{}
	for _, s := range steps {
		byID[s.NodeID] = s
	}
	return byID
}

// A preview writes nothing, so the answer is a sample in the shape the run
// gives, under the field the run uses: the steps after the sink are set up
// against it.
func TestAPreviewShowsTheAnswerAfterAContinuingSink(t *testing.T) {
	steps := simulate(t, SimulationInput{})

	stored := steps["stored"]
	row, _ := stored.Payload["row"].(map[string]any)
	if row == nil || row["preview"] != true || row["written_at"] == nil {
		t.Fatalf("stored payload %v; want a sample answer under row", stored.Payload)
	}
	if !steps["alert"].Skipped {
		t.Errorf("the Failed output ran in a preview where the write landed")
	}
}

// Test as failed: the preview takes the Failed output the way the run does,
// so a workflow's failure handling can be checked before anything fails.
func TestAPreviewCanTakeTheFailedOutput(t *testing.T) {
	steps := simulate(t, SimulationInput{FailWrites: true})

	alert := steps["alert"]
	row, _ := alert.Payload["row"].(map[string]any)
	if alert.Skipped || row == nil || row["error_code"] == nil {
		t.Fatalf("alert step %+v; want it run with the failure under row", alert)
	}
	if !steps["stored"].Skipped {
		t.Errorf("the Written output ran although the write was made to fail")
	}
	if steps["send"].Branch != "error" {
		t.Errorf("send took %q, want error", steps["send"].Branch)
	}
}

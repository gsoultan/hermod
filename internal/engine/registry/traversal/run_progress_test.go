// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package traversal_test

import (
	"errors"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/engine/registry/traversal"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/comm/message"
	pkgengine "github.com/gsoultan/hermod/pkg/engine"
	"github.com/gsoultan/hermod/pkg/engine/telemetry"
)

// S -> C (condition) -true-> X -> Y
//
//	-false-> Z
//
// C sends its record down "true" or "false". The canvas draws the run from
// what the walk records: each step's state, the lines crossed and the steps
// behind the branch not taken.
func runConditionGraph(t *testing.T, branch string, failX bool) *telemetry.RunProgress {
	t.Helper()
	nodeMap := map[string]*storage.WorkflowNode{
		"S": {ID: "S", Type: "source"},
		"C": {ID: "C", Type: "condition"},
		"X": {ID: "X", Type: "transformation"},
		"Y": {ID: "Y", Type: "transformation"},
		"Z": {ID: "Z", Type: "transformation"},
	}
	adj := map[string][]string{"S": {"C"}, "C": {"X", "Z"}, "X": {"Y"}}
	edgeIDs := map[string][]string{"S": {"e-sc"}, "C": {"e-cx", "e-cz"}, "X": {"e-xy"}}
	labels := map[string][]string{"C:X": {"true"}, "C:Z": {"false"}}
	inDegree := map[string]int{"C": 1, "X": 1, "Y": 1, "Z": 1}
	nodeIndex := map[string]int{"S": 0, "C": 1, "X": 2, "Y": 3, "Z": 4}

	reg := &mockRegistry{
		RunWorkflowNodeFn: func(_ string, node *storage.WorkflowNode, msg hermod.Message) ([]hermod.Message, string, error) {
			time.Sleep(time.Millisecond)
			if node.ID == "X" && failX {
				return nil, "", errors.New("deadlock detected")
			}
			msg.Retain()
			if node.ID == "C" {
				return []hermod.Message{msg}, branch, nil
			}
			return []hermod.Message{msg}, "", nil
		},
	}
	eng := pkgengine.NewEngine(nil, nil, nil)
	rec := eng.Runs().Begin("run-1", time.Now())

	msg := message.AcquireMessage()
	msg.SetID("run-1")
	tr := traversal.Acquire(reg, eng, "wf-run", nodeMap, adj, nodeIndex, labels, nil, inDegree, nil)
	tr.EdgeIDs = edgeIDs
	tr.Run = rec
	tr.CurrentMessages[nodeIndex["S"]] = msg
	tr.Traverse(t.Context(), "S")
	traversal.Release(tr)
	rec.Finish(time.Now(), false)
	return eng.GetStatus().Run
}

func TestTraversalRecordsTheRunItWalks(t *testing.T) {
	run := runConditionGraph(t, "true", false)

	for node, want := range map[string]string{
		"S": telemetry.StepDone, "C": telemetry.StepDone, "X": telemetry.StepDone,
		"Y": telemetry.StepDone, "Z": telemetry.StepSkipped,
	} {
		if got := run.Steps[node].State; got != want {
			t.Errorf("step %s = %q, want %q", node, got, want)
		}
	}
	for edge, want := range map[string]int64{"e-sc": 1, "e-cx": 1, "e-xy": 1, "e-cz": 0} {
		if got := run.Edges[edge]; got != want {
			t.Errorf("edge %s crossed %d times, want %d", edge, got, want)
		}
	}
	if run.Steps["X"].DurationMs < 1 {
		t.Errorf("X took %d ms, want its run time", run.Steps["X"].DurationMs)
	}
	if run.Status != telemetry.RunSucceeded {
		t.Errorf("status = %q, want succeeded", run.Status)
	}
}

// A failed step fails the run, and what it would have fed is not run.
func TestTraversalRecordsAFailedStep(t *testing.T) {
	run := runConditionGraph(t, "true", true)
	if s := run.Steps["X"]; s.State != telemetry.StepFailed || s.Error != "deadlock detected" {
		t.Errorf("X = %+v, want failed with its error", s)
	}
	if got := run.Steps["Y"].State; got != telemetry.StepSkipped {
		t.Errorf("Y = %q, want skipped after the failure", got)
	}
	if run.Status != telemetry.RunFailed {
		t.Errorf("status = %q, want failed", run.Status)
	}
}

// A message nobody follows carries no recorder and records nothing.
func TestTraversalWithoutARecorderRecordsNoRun(t *testing.T) {
	eng := pkgengine.NewEngine(nil, nil, nil)
	g := newTelemetryGraph()
	reg := &mockRegistry{RunWorkflowNodeFn: func(_ string, _ *storage.WorkflowNode, msg hermod.Message) ([]hermod.Message, string, error) {
		msg.Retain()
		return []hermod.Message{msg}, "", nil
	}}
	g.run(t, reg, eng, nil, 1)
	if got := eng.GetStatus().Run; got != nil {
		t.Fatalf("run = %+v, want none", got)
	}
}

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
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/engine/registry/traversal"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/comm/message"
	pkgengine "github.com/gsoultan/hermod/pkg/engine"
)

// deadLetters counts what reaches the dead-letter sink.
type deadLetters struct{ n atomic.Int64 }

func (d *deadLetters) Write(context.Context, hermod.Message) error { d.n.Add(1); return nil }
func (d *deadLetters) Ping(context.Context) error                  { return nil }
func (d *deadLetters) Close() error                                { return nil }

// failedSinkWalk runs S -> K, where K is a continuing sink whose write fails.
// K's Written output leads to W and, when failedEdge is set, its Failed output
// leads to F. W and F are ordinary sinks, so what reaches the writer shows
// which output the record took.
func failedSinkWalk(t *testing.T, failedEdge bool) (*traversal.WorkflowTraversal, *mockRegistry, *deadLetters, []pkgengine.Failure) {
	t.Helper()
	reg := &mockRegistry{
		RunWorkflowNodeFn: func(_ string, node *storage.WorkflowNode, msg hermod.Message) ([]hermod.Message, string, error) {
			msg.Retain()
			if node.ID == "K" {
				return []hermod.Message{msg}, "error", errors.New("provider timed out")
			}
			return []hermod.Message{msg}, "", nil
		},
	}
	dlq := &deadLetters{}
	eng := pkgengine.NewEngine(nil, nil, nil)
	eng.SetDeadLetterSink(dlq)
	var heard []pkgengine.Failure
	eng.SetFailureObserver(func(f pkgengine.Failure) { heard = append(heard, f) })

	k := &storage.WorkflowNode{ID: "K", Type: "sink", Config: map[string]any{"sequential": true, "_chained": true}}
	nodeMap := map[string]*storage.WorkflowNode{
		"S": {ID: "S", Type: "source"},
		"K": k,
		"W": {ID: "W", Type: "sink"},
	}
	adj := map[string][]string{"S": {"K"}, "K": {"W"}}
	labels := map[string][]string{"K:W": {"success"}}
	inDegree := map[string]int{"K": 1, "W": 1}
	sinkIdx := map[string]int{"K": 0, "W": 1}
	nodeIndex := map[string]int{"S": 0, "K": 1, "W": 2}
	if failedEdge {
		k.Config["_failed_routed"] = true
		nodeMap["F"] = &storage.WorkflowNode{ID: "F", Type: "sink"}
		adj["K"] = append(adj["K"], "F")
		labels["K:F"] = []string{"error"}
		inDegree["F"] = 1
		sinkIdx["F"] = 2
		nodeIndex["F"] = 3
	}

	src := message.AcquireMessage()
	src.SetID("m1")
	tr := traversal.Acquire(reg, eng, "wf", nodeMap, adj, nodeIndex, labels, nil, inDegree, sinkIdx)
	src.Retain()
	tr.CurrentMessages[nodeIndex["S"]] = src
	tr.Traverse(t.Context(), "S")
	t.Cleanup(func() {
		for _, rm := range tr.Routed {
			rm.Message.Release()
		}
		src.Release()
	})
	return tr, reg, dlq, heard
}

// A failed write on a continuing sink never reached its Failed output: the
// traversal treated every node error as the end of the walk and pruned every
// edge, so a workflow built to do something else when a message was not sent
// dead-lettered it instead, and the Failed output never lit.
func TestAFailedWriteTakesTheFailedOutput(t *testing.T) {
	tr, reg, dlq, heard := failedSinkWalk(t, true)

	if len(tr.Routed) != 1 || tr.Routed[0].SinkIndex != 2 {
		t.Fatalf("routed %v; want the record at F (index 2) and nowhere else", tr.Routed)
	}
	if n := dlq.n.Load(); n != 0 {
		t.Errorf("the record was also dead-lettered %d time(s); the Failed output handled it", n)
	}
	// Handled, so the source can let it go: without this the engine sees a
	// failure, leaves the message unacknowledged, and the source redelivers a
	// record the workflow already dealt with.
	if tr.Unaccounted.Load() || tr.InlineFailed.Load() || !tr.InlineDelivered.Load() {
		t.Errorf("unaccounted %v, inline failed %v, inline delivered %v; want a handled record",
			tr.Unaccounted.Load(), tr.InlineFailed.Load(), tr.InlineDelivered.Load())
	}
	// Still a failure for the error rate and alerts, as decided.
	if len(heard) != 1 || heard[0].DeadLettered {
		t.Errorf("failures heard %+v; want one, not dead-lettered", heard)
	}
	if len(reg.BreakerFailures) != 0 {
		// No breaker on this graph; the count must not have panicked either.
		t.Logf("breaker failures %v", reg.BreakerFailures)
	}
	var warned int
	for _, l := range reg.Logs {
		if strings.Contains(l, "Node K failed") {
			t.Errorf("logged %q; a handled failure is one warning, not an error", l)
		}
		if strings.Contains(l, "Failed output") {
			warned++
		}
	}
	if warned != 1 {
		t.Errorf("logs %q; want one line saying the record took the Failed output", reg.Logs)
	}
}

// With nothing on the Failed output, a failure is handled as it always was.
func TestAFailedWriteWithNothingConnectedIsDeadLettered(t *testing.T) {
	tr, _, dlq, heard := failedSinkWalk(t, false)

	if len(tr.Routed) != 0 {
		t.Errorf("routed %d message(s) past a failed write with no Failed output", len(tr.Routed))
	}
	if dlq.n.Load() != 1 || !tr.DeadLettered.Load() {
		t.Errorf("dead-lettered %d; want the record parked as before", dlq.n.Load())
	}
	if !tr.InlineFailed.Load() || len(heard) != 1 || !heard[0].DeadLettered {
		t.Errorf("inline failed %v, heard %+v", tr.InlineFailed.Load(), heard)
	}
}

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
	"sync/atomic"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/engine/registry/traversal"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/comm/message"
	pkgengine "github.com/gsoultan/hermod/pkg/engine"
	"github.com/gsoultan/hermod/pkg/engine/config"
)

// pausingWalk runs one message through S -> T, where T fails until fixed is
// set, on an engine that pauses on a failure. It returns the halts the engine
// reported and a function that waits for the walk to end.
func pausingWalk(t *testing.T, dlq hermod.Sink, fixed *atomic.Bool, runs *atomic.Int32) (*pkgengine.Engine, <-chan pkgengine.Halt, func()) {
	t.Helper()
	reg := &mockRegistry{
		RunWorkflowNodeFn: func(_ string, node *storage.WorkflowNode, msg hermod.Message) ([]hermod.Message, string, error) {
			if node.ID == "T" {
				runs.Add(1)
				if !fixed.Load() {
					return nil, "", errors.New("lookup table is missing")
				}
			}
			return []hermod.Message{msg}, "", nil
		},
	}
	eng := pkgengine.NewEngine(nil, nil, nil)
	cfg := config.DefaultConfig()
	cfg.OnFailure = config.OnFailurePause
	eng.SetConfig(cfg)
	eng.SetDeadLetterSink(dlq)
	halts := make(chan pkgengine.Halt, 2)
	eng.SetHaltObserver(func(h pkgengine.Halt) { halts <- h }, nil)

	nodeMap := map[string]*storage.WorkflowNode{"S": {ID: "S", Type: "source"}, "T": {ID: "T", Type: "transformation"}}
	nodeIndex := map[string]int{"S": 0, "T": 1}
	msg := message.AcquireMessage()
	msg.SetID("m-1")
	tr := traversal.Acquire(reg, eng, "wf-pause", nodeMap, map[string][]string{"S": {"T"}}, nodeIndex, nil, nil, map[string]int{"T": 1}, nil)
	msg.Retain()
	tr.CurrentMessages[nodeIndex["S"]] = msg

	done := make(chan struct{})
	go func() { defer close(done); tr.Traverse(context.Background(), "S") }()
	return eng, halts, func() {
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("the walk did not end after the pause was answered")
		}
	}
}

func nextHalt(t *testing.T, halts <-chan pkgengine.Halt) pkgengine.Halt {
	t.Helper()
	select {
	case h := <-halts:
		return h
	case <-time.After(5 * time.Second):
		t.Fatal("the failed node did not pause the workflow")
		return pkgengine.Halt{}
	}
}

// A step that fails pauses the workflow like a failed write, rather than
// being parked while the messages behind it go on. Retried once its cause is
// fixed, the step runs again and the message is not parked.
func TestAFailedStepPausesAndRunsAgainOnRetry(t *testing.T) {
	var fixed atomic.Bool
	var runs atomic.Int32
	dlq := &capturingSink{}
	eng, halts, wait := pausingWalk(t, dlq, &fixed, &runs)

	h := nextHalt(t, halts)
	if h.NodeID != "T" || h.MessageID != "m-1" {
		t.Errorf("halt = %+v; want it to name step T and message m-1", h)
	}
	fixed.Store(true)
	if err := eng.Resolve(h.ID, pkgengine.Resolution{Action: pkgengine.HaltRetry}); err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	wait()
	if n := runs.Load(); n != 2 {
		t.Errorf("step T ran %d times, want 2: once failing, once on the retry", n)
	}
	if got := dlq.written(); len(got) != 0 {
		t.Errorf("parked %v; a retried step that succeeded is not a dead letter", got)
	}
}

// Skipping a failed step parks the message where it failed, as a dead letter.
func TestASkippedStepIsParked(t *testing.T) {
	var fixed atomic.Bool
	var runs atomic.Int32
	dlq := &capturingSink{}
	eng, halts, wait := pausingWalk(t, dlq, &fixed, &runs)

	h := nextHalt(t, halts)
	if err := eng.Resolve(h.ID, pkgengine.Resolution{Action: pkgengine.HaltSkip}); err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	wait()
	if got := dlq.written(); len(got) != 1 || got[0] != "m-1" {
		t.Errorf("parked %v, want [m-1]", got)
	}
}

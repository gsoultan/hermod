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
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/comm/transformer"
	pkgengine "github.com/gsoultan/hermod/pkg/engine"
)

// gateTransformer fails every message until it is opened.
type gateTransformer struct{ open atomic.Bool }

func (g *gateTransformer) Transform(_ context.Context, msg hermod.Message, _ map[string]any) (hermod.Message, error) {
	if !g.open.Load() {
		return nil, errors.New("customer 42 does not exist yet")
	}
	return msg, nil
}

var pauseGate = func() *gateTransformer {
	g := &gateTransformer{}
	transformer.Register("test_pause_gate", g)
	return g
}()

// haltStorage records every pause the registry reports, as the workflow's
// own record would hold it.
type haltStorage struct {
	*pipeDeadLetterStorage
	mu    sync.Mutex
	halt  *storage.WorkflowHalt
	saves int
}

func (s *haltStorage) SetWorkflowHalt(_ context.Context, _ string, h *storage.WorkflowHalt) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.halt, s.saves = h, s.saves+1
	return nil
}

func (s *haltStorage) current() (*storage.WorkflowHalt, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.halt, s.saves
}

func (s *haltStorage) GetWorkflow(ctx context.Context, id string) (storage.Workflow, error) {
	wf, err := s.pipeDeadLetterStorage.GetWorkflow(ctx, id)
	if h, _ := s.current(); h != nil {
		wf.Halt = h
	}
	return wf, err
}

func pauseWorkflow() storage.Workflow {
	return storage.Workflow{
		ID:   "wf-pause",
		Name: "wf-pause",
		Nodes: []storage.WorkflowNode{
			{ID: "src", Type: "source", RefID: "s-records"},
			{ID: "lookup", Type: "transformation", Config: map[string]any{"transType": "test_pause_gate"}},
			{ID: "out", Type: "sink", RefID: "snk-out"},
		},
		Edges: []storage.WorkflowEdge{
			{ID: "e1", SourceID: "src", TargetID: "lookup"},
			{ID: "e2", SourceID: "lookup", TargetID: "out"},
		},
		OnFailure:     storage.OnFailurePause,
		MaxRetries:    1,
		RetryInterval: "5ms",
	}
}

func startPaused(t *testing.T) (*Registry, *haltStorage, map[string]*pipeSink, *storage.WorkflowHalt) {
	t.Helper()
	pauseGate.open.Store(false)
	st := &haltStorage{pipeDeadLetterStorage: newPipeDeadLetterStorage()}
	reg := NewRegistry(st)
	sinks := map[string]*pipeSink{"snk-out": {name: "out"}}
	stop := startForeachPipeline(t, reg, pauseWorkflow(), &arraySource{count: 1}, sinks)
	t.Cleanup(stop)

	var h *storage.WorkflowHalt
	if !waitUntil(t, 15*time.Second, "the workflow to report its pause", func() bool {
		h, _ = st.current()
		return h != nil
	}) {
		t.Fatal("a workflow set to pause never reported a pause")
	}
	return reg, st, sinks, h
}

// A pause is reported on the workflow's own record, with what failed and
// where, so the page can show it whichever process runs the workflow.
func TestAPauseIsReportedOnTheWorkflow(t *testing.T) {
	_, _, sinks, h := startPaused(t)
	if h.ID == "" || h.NodeID != "lookup" || h.Error == "" || h.Decision != nil {
		t.Fatalf("reported %+v", h)
	}
	if n := sinks["snk-out"].count(); n != 0 {
		t.Errorf("%d message(s) reached the sink past a paused step", n)
	}
}

// Answered with a retry, the step runs again, the message goes through and
// the pause is cleared from the record.
func TestRetryingAPauseDeliversTheMessageAndClearsIt(t *testing.T) {
	reg, st, sinks, h := startPaused(t)
	pauseGate.open.Store(true)
	if err := reg.ResolveHalt(t.Context(), "wf-pause", h.ID, storage.HaltDecision{Action: storage.HaltRetry, By: "gembit"}); err != nil {
		t.Fatalf("ResolveHalt: %v", err)
	}
	if !waitUntil(t, 15*time.Second, "the retried message to be delivered", func() bool {
		return sinks["snk-out"].count() == 1
	}) {
		t.Fatal("the retried message never reached the sink")
	}
	if !waitUntil(t, 5*time.Second, "the pause to be cleared", func() bool {
		cur, _ := st.current()
		return cur == nil
	}) {
		t.Error("the pause stayed on the record after it was answered")
	}
}

// Skipped, the message is parked in Dead Letters and the workflow moves on.
func TestSkippingAPauseParksTheMessage(t *testing.T) {
	reg, st, sinks, h := startPaused(t)
	if err := reg.ResolveHalt(t.Context(), "wf-pause", h.ID, storage.HaltDecision{Action: storage.HaltSkip}); err != nil {
		t.Fatalf("ResolveHalt: %v", err)
	}
	if !waitUntil(t, 15*time.Second, "the skipped message to be parked", func() bool {
		return len(st.all()) == 1
	}) {
		t.Fatal("the skipped message was never parked")
	}
	if n := sinks["snk-out"].count(); n != 0 {
		t.Errorf("a skipped message reached the sink %d time(s)", n)
	}
}

// An answer to a pause that is not the current one is refused, so a stale
// page cannot skip a message it never showed.
func TestAnAnswerToAnotherPauseIsRefused(t *testing.T) {
	reg, _, _, _ := startPaused(t)
	err := reg.ResolveHalt(t.Context(), "wf-pause", "not-this-one", storage.HaltDecision{Action: storage.HaltSkip})
	if !errors.Is(err, pkgengine.ErrNoSuchHalt) {
		t.Fatalf("ResolveHalt = %v, want ErrNoSuchHalt", err)
	}
}

// When the workflow runs in another process, the answer is kept on the
// workflow's record, and that process applies it on its next sync.
func TestAnAnswerForAWorkflowRunningElsewhereIsKeptForIt(t *testing.T) {
	st := &haltStorage{pipeDeadLetterStorage: newPipeDeadLetterStorage()}
	st.halt = &storage.WorkflowHalt{ID: "h-1", Error: "boom"}
	reg := NewRegistry(st)
	t.Cleanup(reg.Close)

	if err := reg.ResolveHalt(t.Context(), "wf-remote", "h-1", storage.HaltDecision{Action: storage.HaltRetry, By: "gembit"}); err != nil {
		t.Fatalf("ResolveHalt: %v", err)
	}
	h, _ := st.current()
	if h == nil || h.Decision == nil || h.Decision.Action != storage.HaltRetry || h.Decision.By != "gembit" || h.Decision.At.IsZero() {
		t.Fatalf("kept %+v", h)
	}
	if err := reg.ResolveHalt(t.Context(), "wf-remote", "h-1", storage.HaltDecision{Action: storage.HaltSkip}); !errors.Is(err, pkgengine.ErrHaltDecided) {
		t.Errorf("a second answer = %v, want ErrHaltDecided", err)
	}
	if err := reg.ResolveHalt(t.Context(), "wf-remote", "h-2", storage.HaltDecision{Action: storage.HaltSkip}); !errors.Is(err, pkgengine.ErrNoSuchHalt) {
		t.Errorf("an answer to another pause = %v, want ErrNoSuchHalt", err)
	}
}

// The process running the workflow applies an answer it finds on the record.
func TestAKeptAnswerIsAppliedByTheProcessRunningTheWorkflow(t *testing.T) {
	reg, _, sinks, h := startPaused(t)
	pauseGate.open.Store(true)
	decided := *h
	decided.Decision = &storage.HaltDecision{Action: storage.HaltRetry, By: "gembit", At: time.Now()}
	wf := pauseWorkflow()
	wf.Halt = &decided

	if !reg.ApplyHaltDecision(wf) {
		t.Fatal("the kept answer was not applied")
	}
	if !waitUntil(t, 15*time.Second, "the retried message to be delivered", func() bool {
		return sinks["snk-out"].count() == 1
	}) {
		t.Fatal("the retried message never reached the sink")
	}
	if reg.ApplyHaltDecision(wf) {
		t.Error("the same answer was applied twice")
	}
}

// A pause left on the record by an engine that stopped is cleared when the
// workflow starts: the message is still on the source, and pauses again with
// a pause of its own if it fails again.
func TestAStalePauseIsClearedWhenTheWorkflowStarts(t *testing.T) {
	pauseGate.open.Store(true)
	st := &haltStorage{pipeDeadLetterStorage: newPipeDeadLetterStorage()}
	reg := NewRegistry(st)
	wf := pauseWorkflow()
	wf.Halt = &storage.WorkflowHalt{ID: "old", Error: "boom"}
	st.halt = wf.Halt
	sinks := map[string]*pipeSink{"snk-out": {name: "out"}}
	stop := startForeachPipeline(t, reg, wf, &arraySource{count: 1}, sinks)
	t.Cleanup(stop)

	if !waitUntil(t, 5*time.Second, "the stale pause to be cleared", func() bool {
		h, _ := st.current()
		return h == nil
	}) {
		t.Fatal("a pause from an earlier run stayed on the record")
	}
}

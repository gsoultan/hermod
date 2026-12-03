// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package worker

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/engine/registry"
	"github.com/gsoultan/hermod/internal/factory"
	"github.com/gsoultan/hermod/internal/storage"
)

func TestRestartStormIsRaisedOnceTheLimitIsReachedInTheWindow(t *testing.T) {
	var s restartStorm
	start := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	for i := range restartStormLimit - 1 {
		if _, alarm := s.note("wf", start.Add(time.Duration(i)*10*time.Second)); alarm {
			t.Fatalf("alarm raised after %d restarts, want it only at %d", i+1, restartStormLimit)
		}
	}
	count, alarm := s.note("wf", start.Add(time.Minute))
	if !alarm || count != restartStormLimit {
		t.Fatalf("note = (%d, %v), want (%d, true)", count, alarm, restartStormLimit)
	}
	// Raised once per window, not on every restart after it: at 360 restarts
	// an hour, an ERROR per restart would bury the line that matters.
	// A storm that keeps going is raised again once a window has passed.
	raised := 0
	for at := time.Minute + 10*time.Second; at <= time.Minute+restartStormWindow; at += 10 * time.Second {
		if _, alarm := s.note("wf", start.Add(at)); alarm {
			raised++
			if at < time.Minute+restartStormWindow {
				t.Errorf("alarm raised again %s into the same window", at-time.Minute)
			}
		}
	}
	if raised != 1 {
		t.Errorf("a storm that lasted another window was raised %d more time(s), want 1", raised)
	}
}

func TestRestartsSpreadOverTimeAreNotAStorm(t *testing.T) {
	var s restartStorm
	start := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	gap := restartStormWindow / time.Duration(restartStormLimit-1)
	for i := range restartStormLimit * 3 {
		if _, alarm := s.note("wf", start.Add(time.Duration(i)*gap)); alarm {
			t.Fatalf("restart %d, %s apart, was called a storm", i+1, gap)
		}
	}
}

func TestRestartStormCountsEachWorkflowApart(t *testing.T) {
	var s restartStorm
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	for i := range restartStormLimit - 1 {
		s.note("a", now.Add(time.Duration(i)*time.Second))
		s.note("b", now.Add(time.Duration(i)*time.Second))
	}
	s.forget("a")
	if _, alarm := s.note("a", now.Add(time.Minute)); alarm {
		t.Error("a workflow's restarts were remembered after forget")
	}
	if _, alarm := s.note("b", now.Add(time.Minute)); !alarm {
		t.Error("one workflow's storm was missed")
	}
}

// loggingStorage records the workflow logs the worker writes.
type loggingStorage struct {
	mockSimpleStorage
	mu   sync.Mutex
	logs []storage.Log
}

func (s *loggingStorage) CreateLog(_ context.Context, l storage.Log) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.logs = append(s.logs, l)
	return nil
}

func (s *loggingStorage) errorsFor(id string) []storage.Log {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []storage.Log
	for _, l := range s.logs {
		if l.WorkflowID == id && l.Level == "ERROR" {
			out = append(out, l)
		}
	}
	return out
}

type idleSource struct{}

func (idleSource) Read(ctx context.Context) (hermod.Message, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}
func (idleSource) Ack(context.Context, hermod.Message) error { return nil }
func (idleSource) Ping(context.Context) error                { return nil }
func (idleSource) Close() error                              { return nil }

type idleSink struct{}

func (idleSink) Write(context.Context, hermod.Message) error { return nil }
func (idleSink) Ping(context.Context) error                  { return nil }
func (idleSink) Close() error                                { return nil }

// A workflow restarted every sync used to leave one INFO line per restart in
// the process log, "config changed, restarting", naming neither what changed
// nor that it kept happening. 181 workflows restarted 360 times an hour for
// days before anyone looked. A storm must reach the workflow's own log as an
// ERROR, saying what the worker saw change.
func TestARestartStormIsLoggedOnTheWorkflowWithWhatChanged(t *testing.T) {
	st := &loggingStorage{}
	reg := registry.NewRegistry(st)
	reg.SetFactories(
		func(factory.SourceConfig) (hermod.Source, error) { return idleSource{}, nil },
		func(factory.SinkConfig) (hermod.Sink, error) { return idleSink{}, nil },
	)
	w := NewWorker(st, reg)

	saved := func(label string) storage.Workflow {
		return storage.Workflow{
			ID: "wf-storm", Name: "storm", Active: true,
			Nodes: []storage.WorkflowNode{
				{ID: "src", Type: "source", RefID: "s1"},
				{ID: "out", Type: "sink", RefID: "k1", Config: map[string]any{"label": label}},
			},
			Edges: []storage.WorkflowEdge{{ID: "e1", SourceID: "src", TargetID: "out"}},
		}
	}
	if err := reg.StartWorkflow("wf-storm", saved("v0")); err != nil {
		t.Fatalf("StartWorkflow: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = reg.StopEngine(ctx, "wf-storm")
	})

	// Nothing has changed yet, so nothing may count as a restart.
	if w.hasConfigChanged(saved("v0"), SyncContext{}) {
		t.Fatal("the workflow read as changed before anything changed it")
	}

	for i := range restartStormLimit {
		w.handleRunningWorkflow(t.Context(), saved(string(rune('a'+i))), SyncContext{})
	}

	logged := st.errorsFor("wf-storm")
	if len(logged) != 1 {
		t.Fatalf("the workflow's log holds %d ERROR line(s) after %d restarts, want 1", len(logged), restartStormLimit)
	}
	if !strings.Contains(logged[0].Message, "nodes") {
		t.Errorf("the storm line %q does not say what changed", logged[0].Message)
	}
}

func TestConfigChangeNamesWhatDiffers(t *testing.T) {
	cur := storage.Workflow{ID: "wf", Name: "a", Nodes: []storage.WorkflowNode{{ID: "n"}}}
	tests := []struct {
		name string
		next storage.Workflow
		want string
	}{
		{"unchanged", cur, ""},
		{"nodes", storage.Workflow{ID: "wf", Name: "a", Nodes: []storage.WorkflowNode{{ID: "m"}}}, "nodes"},
		{"edges", storage.Workflow{ID: "wf", Name: "a", Nodes: cur.Nodes, Edges: []storage.WorkflowEdge{{ID: "e"}}}, "edges"},
		{"settings", storage.Workflow{ID: "wf", Name: "b", Nodes: cur.Nodes}, "workflow settings"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := workflowChange(cur, tt.next); got != tt.want {
				t.Errorf("workflowChange = %q, want %q", got, tt.want)
			}
		})
	}
}

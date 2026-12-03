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
	"testing"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/engine/registry"
	"github.com/gsoultan/hermod/internal/factory"
	"github.com/gsoultan/hermod/internal/storage"
)

// sequentialSinkStorage stores its sink the way the sink form saves every sink:
// with the sequential flag present, false unless someone ticked it.
type sequentialSinkStorage struct {
	mockSimpleStorage
}

func (s *sequentialSinkStorage) GetSink(_ context.Context, id string) (storage.Sink, error) {
	return storage.Sink{ID: id, Type: "stdout", Config: map[string]string{"sequential": "false"}}, nil
}

// A workflow nobody edited must not read as changed on the next sync.
//
// It did, on every sync, for every workflow whose sink came from the sink form:
// starting the workflow wrote the sink's sequential flag into the workflow the
// registry reports back, so the comparison below never matched again. In
// production that restarted all 181 workflows on a worker every 10 seconds, and
// a CDC workflow behind on its slot went back to the slot's restart_lsn each
// time and never caught up.
func TestAnUnchangedWorkflowIsNotRestartedOnTheNextSync(t *testing.T) {
	reg := registry.NewRegistry(&sequentialSinkStorage{})
	reg.SetFactories(
		func(factory.SourceConfig) (hermod.Source, error) { return &mockSource{}, nil },
		func(factory.SinkConfig) (hermod.Sink, error) { return &mockSink{}, nil },
	)
	w := NewWorker(nil, reg)

	wf := storage.Workflow{
		ID: "wf-unchanged", Name: "unchanged", Active: true,
		Nodes: []storage.WorkflowNode{
			{ID: "src", Type: "source", RefID: "s1"},
			{ID: "out", Type: "sink", RefID: "k1", Config: map[string]any{"label": "Out"}},
		},
		Edges: []storage.WorkflowEdge{{ID: "e1", SourceID: "src", TargetID: "out"}},
	}
	if err := reg.StartWorkflow(wf.ID, wf); err != nil {
		t.Fatalf("StartWorkflow: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = reg.StopEngine(ctx, wf.ID)
	})

	// What the next sync reads from storage: the same workflow, decoded afresh.
	next := wf
	next.Nodes = []storage.WorkflowNode{
		{ID: "src", Type: "source", RefID: "s1"},
		{ID: "out", Type: "sink", RefID: "k1", Config: map[string]any{"label": "Out"}},
	}
	if w.hasConfigChanged(next, SyncContext{}) {
		t.Fatal("the sync saw a change in a workflow nobody edited, so it would restart it on every tick")
	}
}

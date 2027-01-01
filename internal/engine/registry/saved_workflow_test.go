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
	"encoding/json"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/factory"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/infra/state"
)

// sequentialSinkStorage stores every sink the way the sink form saves one: with
// the sequential flag present, false unless someone ticked it.
type sequentialSinkStorage struct {
	*pipeStorage
}

func (s sequentialSinkStorage) GetSink(_ context.Context, id string) (storage.Sink, error) {
	return storage.Sink{ID: id, Name: id, Type: "test", Config: map[string]string{"sequential": "false"}}, nil
}

// The worker restarts a running workflow whenever the stored one differs from
// GetWorkflowConfig, so that must report the workflow exactly as it was stored.
//
// It did not. Starting a workflow copies a sink's sequential flag onto its node
// and prepares transformation nodes, and it did so through the same node config
// maps the saved copy held. The saved copy then never matched storage again, so
// every sync — every 10 seconds — read as "config changed" and restarted every
// workflow on the worker. A CDC workflow behind on its slot never caught up: each
// restart went back to the slot's restart_lsn.
func TestStartingAWorkflowKeepsItsSavedConfigAsStored(t *testing.T) {
	reg := NewRegistry(sequentialSinkStorage{newPipeStorage()})
	reg.SetStateStore(state.NewMemoryStore())
	reg.SetFactories(
		func(factory.SourceConfig) (hermod.Source, error) { return &arraySource{count: 1}, nil },
		func(factory.SinkConfig) (hermod.Sink, error) { return &pipeSink{name: "out"}, nil },
	)

	wf := storage.Workflow{
		ID: "wf-saved-as-stored", Name: "wf-saved-as-stored",
		Nodes: []storage.WorkflowNode{
			{ID: "src", Type: "source", RefID: "s-orders"},
			{ID: "out", Type: "sink", RefID: "snk-out", Config: map[string]any{"label": "Out"}},
		},
		Edges: []storage.WorkflowEdge{{ID: "e1", SourceID: "src", TargetID: "out"}},
	}
	stored, err := json.Marshal(wf.Nodes)
	if err != nil {
		t.Fatal(err)
	}

	if err := reg.StartWorkflow(wf.ID, wf); err != nil {
		t.Fatalf("StartWorkflow: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = reg.StopEngine(ctx, wf.ID)
	})

	saved, ok := reg.GetWorkflowConfig(wf.ID)
	if !ok {
		t.Fatal("GetWorkflowConfig: the started workflow is not reported")
	}
	got, err := json.Marshal(saved.Nodes)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(stored) {
		t.Fatalf("the saved workflow changed when it started, so every sync would restart it\nstored: %s\nsaved:  %s", stored, got)
	}
}

// Starting, running once and previewing a workflow prepare its nodes, and the
// nodes are shared with the caller even when the Workflow is passed by value.
// Writing into them raced anyone else holding the same workflow: a worker's
// sync starting a workflow while another compared it failed
// TestWorkerConcurrentSyncIsSafe now and then in CI.
func TestPreparingAWorkflowLeavesTheCallersNodesAlone(t *testing.T) {
	runs := map[string]func(*testing.T, *Registry, storage.Workflow) error{
		"start": func(t *testing.T, reg *Registry, wf storage.Workflow) error {
			t.Cleanup(func() {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				_ = reg.StopEngine(ctx, wf.ID)
			})
			return reg.StartWorkflow(wf.ID, wf)
		},
		"run once": func(t *testing.T, reg *Registry, wf storage.Workflow) error {
			_, err := reg.RunWorkflowOnce(t.Context(), wf, inputMessage(map[string]any{"id": 1}), "")
			return err
		},
		"preview": func(t *testing.T, reg *Registry, wf storage.Workflow) error {
			_, err := reg.SimulateWorkflow(t.Context(), wf, SimulationInput{Message: inputMessage(map[string]any{"id": 1})})
			return err
		},
	}
	for name, run := range runs {
		t.Run(name, func(t *testing.T) {
			reg := NewRegistry(sequentialSinkStorage{newPipeStorage()})
			reg.SetStateStore(state.NewMemoryStore())
			reg.SetFactories(
				func(factory.SourceConfig) (hermod.Source, error) { return &arraySource{count: 1}, nil },
				func(factory.SinkConfig) (hermod.Sink, error) { return &pipeSink{name: "out"}, nil },
			)
			wf := storage.Workflow{
				ID: "wf-callers-nodes", Name: "wf-callers-nodes",
				Nodes: []storage.WorkflowNode{
					{ID: "src", Type: "source", RefID: "s-orders"},
					{ID: "out", Type: "sink", RefID: "snk-out", Config: map[string]any{"label": "Out"}},
				},
				Edges: []storage.WorkflowEdge{{ID: "e1", SourceID: "src", TargetID: "out"}},
			}
			before, err := json.Marshal(wf.Nodes)
			if err != nil {
				t.Fatal(err)
			}
			if err := run(t, reg, wf); err != nil {
				t.Fatal(err)
			}
			after, err := json.Marshal(wf.Nodes)
			if err != nil {
				t.Fatal(err)
			}
			if string(after) != string(before) {
				t.Fatalf("the caller's nodes were written\nbefore: %s\nafter:  %s", before, after)
			}
		})
	}
}

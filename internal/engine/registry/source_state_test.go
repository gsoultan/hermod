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
	"maps"
	"testing"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/factory"
	"github.com/gsoultan/hermod/internal/storage"
)

// A source's saved position is written by every Ack straight to storage, but
// a workflow started its sources from the registry's cached copy of the
// source, cached on the first start before any position existed. Stopping
// and starting a MySQL flow in the same process therefore began from "now"
// and skipped every change written while it was stopped, without a word.
// Found end to end: rows written during a stop never arrived.
func TestAStartedFlowResumesFromTheSourcesSavedPosition(t *testing.T) {
	store := &gapSourceStore{src: storage.Source{ID: "src-1", Type: "mysql", Config: map[string]string{}}}
	r := NewRegistry(store)
	var got map[string]string
	r.SetSourceFactory(func(cfg factory.SourceConfig) (hermod.Source, error) {
		got = maps.Clone(cfg.State)
		return &isoSource{name: "s", limit: 1}, nil
	})
	wf := storage.Workflow{ID: "wf", Nodes: []storage.WorkflowNode{{ID: "n1", Type: "source", RefID: "src-1"}}}

	if _, ms, err := r.buildWorkflowSources(t.Context(), wf); err != nil {
		t.Fatalf("first start: %v", err)
	} else {
		ms.Close()
	}
	// Acknowledged while running, then the flow is stopped.
	store.src.State = map[string]string{"binlog_file": "binlog.000006", "binlog_pos": "83391"}

	if _, ms, err := r.buildWorkflowSources(t.Context(), wf); err != nil {
		t.Fatalf("second start: %v", err)
	} else {
		ms.Close()
	}
	if got["binlog_file"] != "binlog.000006" || got["binlog_pos"] != "83391" {
		t.Errorf("the second start was given state %v, want the position saved before the stop", got)
	}
}

// A worker that cannot reach storage still starts from what it last knew.
func TestAStartUsesTheCachedSourceWhenStorageIsDown(t *testing.T) {
	store := &flakySourceStore{gapSourceStore: gapSourceStore{src: storage.Source{ID: "src-1", Type: "mysql"}}}
	r := NewRegistry(store)
	if _, err := r.GetSourceConfig(t.Context(), "src-1"); err != nil {
		t.Fatal(err)
	}
	store.down = true
	src, err := r.sourceToStart(t.Context(), "src-1")
	if err != nil || src.ID != "src-1" {
		t.Errorf("sourceToStart with storage down = %+v, %v", src, err)
	}
}

type flakySourceStore struct {
	gapSourceStore
	down bool
}

func (s *flakySourceStore) GetSource(ctx context.Context, id string) (storage.Source, error) {
	if s.down {
		return storage.Source{}, errors.New("storage unreachable")
	}
	return s.gapSourceStore.GetSource(ctx, id)
}

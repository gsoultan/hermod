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

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/engine/telemetry"
)

type gapSettingStore struct {
	countingStatusStore
	smu      sync.Mutex
	settings map[string]string
	saves    int
}

func (s *gapSettingStore) SaveSetting(_ context.Context, key, value string) error {
	s.smu.Lock()
	defer s.smu.Unlock()
	if s.settings == nil {
		s.settings = map[string]string{}
	}
	s.settings[key] = value
	s.saves++
	return nil
}

func (s *gapSettingStore) GetSetting(_ context.Context, key string) (string, error) {
	s.smu.Lock()
	defer s.smu.Unlock()
	return s.settings[key], nil
}

// The gap is kept where the API can read it, so the flow page can say what
// is missing and offer the two ways on. The engine resends it on every
// health tick; it is stored once per gap, not once per tick.
func TestAGapIsKeptOncePerGapForTheFlowPage(t *testing.T) {
	store := &gapSettingStore{}
	r := NewRegistry(store)
	gate := newStatusWriteGate()
	var dlq atomic.Bool
	gap := &hermod.ChangesMissing{Engine: "sqlserver", Table: "dbo.orders", LastRead: "0A", OldestKept: "0F", Cause: "cleanup"}
	update := telemetry.StatusUpdate{WorkflowID: "wf", EngineStatus: "error:changes_missing", ChangesMissing: gap}

	for range 3 {
		r.applyStatusUpdate(t.Context(), "wf", gate, update, &dlq)
	}
	if store.saves != 1 {
		t.Fatalf("stored the gap %d times, want once", store.saves)
	}
	got, err := r.ChangesMissing(t.Context(), "wf")
	if err != nil || got == nil || got.OldestKept != "0F" || got.Table != "dbo.orders" {
		t.Fatalf("ChangesMissing = %+v, %v", got, err)
	}

	if err := r.ClearChangesMissing(t.Context(), "wf"); err != nil {
		t.Fatal(err)
	}
	if got, _ := r.ChangesMissing(t.Context(), "wf"); got != nil {
		t.Fatalf("after clearing, ChangesMissing = %+v", got)
	}
}

type gapSourceStore struct {
	gapSettingStore
	src storage.Source
}

func (s *gapSourceStore) GetSource(_ context.Context, id string) (storage.Source, error) {
	if id != s.src.ID {
		return storage.Source{}, storage.ErrNotFound
	}
	return s.src, nil
}

func (s *gapSourceStore) UpdateSource(_ context.Context, src storage.Source) error {
	s.src = src
	return nil
}

// Continuing past a gap is recorded on the source as the oldest position
// the person accepted, so the source starts there once and reports any
// later gap again; and the gap is forgotten so the flow page stops asking.
func TestAcceptingAGapRecordsItOnTheSourceAndForgetsIt(t *testing.T) {
	store := &gapSourceStore{src: storage.Source{ID: "src-1", Type: "mssql", Config: map[string]string{"tables": "dbo.orders"}}}
	r := NewRegistry(store)
	gap := `{"source_id":"src-1","engine":"sqlserver","table":"dbo.orders","last_read":"0A","oldest_kept":"0F","cause":"cleanup"}`
	_ = store.SaveSetting(t.Context(), changesMissingKey("wf"), gap)

	got, err := r.AcceptChangesMissing(t.Context(), "wf")
	if err != nil || got == nil || got.Table != "dbo.orders" {
		t.Fatalf("AcceptChangesMissing = %+v, %v", got, err)
	}
	if store.src.Config["gap_accepted_lsn"] != "0F" {
		t.Fatalf("source config = %v", store.src.Config)
	}
	if still, _ := r.ChangesMissing(t.Context(), "wf"); still != nil {
		t.Fatalf("the gap is still there: %+v", still)
	}
	if _, err := r.AcceptChangesMissing(t.Context(), "wf"); !errors.Is(err, ErrNoChangesMissing) {
		t.Fatalf("accepting twice: %v, want ErrNoChangesMissing", err)
	}
}

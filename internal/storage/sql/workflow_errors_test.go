// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package sql

import (
	"errors"
	"testing"
	"time"

	"github.com/gsoultan/hermod/internal/storage"
)

func workflowErrorStore(t *testing.T) storage.WorkflowErrorStore {
	t.Helper()
	var st storage.Storage = newRotationStorage(t)
	es, ok := st.(storage.WorkflowErrorStore)
	if !ok {
		t.Fatal("the SQL store does not implement WorkflowErrorStore")
	}
	return es
}

func problem(id, vhost, wf string, n int64, at time.Time) storage.WorkflowError {
	return storage.WorkflowError{
		ID: id, VHost: vhost, WorkflowID: wf, NodeID: "find-customer", Kind: storage.WorkflowErrorMessages,
		CauseKey: "diagnosis:slow_query", Headline: "The lookup's own query was too slow", Error: "lookup timed out",
		Diagnosis: `{"kind":"slow_query","headline":"The lookup's own query was too slow"}`,
		Count:     n, FirstFailedAt: at, LastFailedAt: at, LastMessageID: "m-" + id, DeadLettered: true,
	}
}

// Each flush adds what was counted since the last; the row holds the total.
func TestWorkflowErrorsAccumulateAcrossFlushes(t *testing.T) {
	es := workflowErrorStore(t)
	ctx := t.Context()
	t0 := time.Date(2026, 12, 1, 9, 41, 0, 0, time.UTC)

	if err := es.AddWorkflowErrors(ctx, []storage.WorkflowError{problem("e1", "prod", "wf-1", 200, t0)}); err != nil {
		t.Fatal(err)
	}
	later := problem("e1", "prod", "wf-1", 12, t0.Add(time.Minute))
	later.LastMessageID = "m-latest"
	if err := es.AddWorkflowErrors(ctx, []storage.WorkflowError{later}); err != nil {
		t.Fatal(err)
	}
	got, err := es.GetWorkflowError(ctx, "e1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Count != 212 || !got.FirstFailedAt.Equal(t0) || !got.LastFailedAt.Equal(t0.Add(time.Minute)) ||
		got.LastMessageID != "m-latest" || !got.DeadLettered || got.Diagnosis == "" || got.NodeID != "find-customer" {
		t.Fatalf("got %+v", got)
	}
}

func TestWorkflowErrorsListByVHostOpenAndLatestFirst(t *testing.T) {
	es := workflowErrorStore(t)
	ctx := t.Context()
	t0 := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	if err := es.AddWorkflowErrors(ctx, []storage.WorkflowError{
		problem("old", "prod", "wf-1", 1, t0),
		problem("new", "prod", "wf-2", 1, t0.Add(time.Hour)),
		problem("other", "staging", "wf-3", 1, t0.Add(2*time.Hour)),
	}); err != nil {
		t.Fatal(err)
	}
	if err := es.FixWorkflowError(ctx, "old", "gembit", t0.Add(90*time.Minute)); err != nil {
		t.Fatal(err)
	}

	all, err := es.ListWorkflowErrors(ctx, storage.WorkflowErrorFilter{VHosts: []string{"prod"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || all[0].ID != "new" || all[1].ID != "old" || all[1].FixedBy != "gembit" || all[1].FixedAt.IsZero() {
		t.Fatalf("got %+v", all)
	}
	open, err := es.ListWorkflowErrors(ctx, storage.WorkflowErrorFilter{VHosts: []string{"prod"}, Open: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(open) != 1 || open[0].ID != "new" {
		t.Fatalf("open problems: %+v", open)
	}
	since, err := es.ListWorkflowErrors(ctx, storage.WorkflowErrorFilter{Since: t0.Add(90 * time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	if len(since) != 1 || since[0].ID != "other" {
		t.Fatalf("since: %+v", since)
	}
}

func TestFixingAMissingWorkflowErrorIsNotFound(t *testing.T) {
	es := workflowErrorStore(t)
	if err := es.FixWorkflowError(t.Context(), "nope", "x", time.Now()); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("got %v, want ErrNotFound", err)
	}
}

func TestPurgeWorkflowErrorsRemovesOnlyOldOnes(t *testing.T) {
	es := workflowErrorStore(t)
	ctx := t.Context()
	t0 := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	_ = es.AddWorkflowErrors(ctx, []storage.WorkflowError{problem("a", "", "wf", 1, t0), problem("b", "", "wf", 1, t0.AddDate(0, 0, 20))})
	n, err := es.PurgeWorkflowErrors(ctx, t0.AddDate(0, 0, 10))
	if err != nil || n != 1 {
		t.Fatalf("purged %d, err %v", n, err)
	}
	if _, err := es.GetWorkflowError(ctx, "b"); err != nil {
		t.Fatalf("the recent one went too: %v", err)
	}
}

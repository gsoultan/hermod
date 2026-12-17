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
	"database/sql"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/gsoultan/hermod/internal/storage"
)

// form_submissions holds every answer a form ever received, uploaded files
// included, base64 inside the row. Nothing deleted a row once its workflow had
// read it, so the platform database grew by every file anyone uploaded.

// checkFormSubmissionPurge is the contract every SQL engine must keep: only a
// completed submission older than the cutoff goes, oldest first, at most limit
// at a time.
func checkFormSubmissionPurge(t *testing.T, st *sqlStorage, prefix string) {
	t.Helper()
	ctx := t.Context()
	old := time.Now().Add(-40 * 24 * time.Hour)
	cutoff := time.Now().Add(-30 * 24 * time.Hour)

	rows := []storage.FormSubmission{
		{ID: "old-done-1", Timestamp: old, Status: "completed"},
		{ID: "old-done-2", Timestamp: old.Add(time.Minute), Status: "completed"},
		{ID: "old-done-3", Timestamp: old.Add(2 * time.Minute), Status: "completed"},
		// Not yet read by its workflow: the only copy of the answers.
		{ID: "old-pending", Timestamp: old, Status: "pending"},
		// Read but not acknowledged: the workflow may still fail and retry.
		{ID: "old-processing", Timestamp: old, Status: "processing"},
		{ID: "old-failed", Timestamp: old, Status: "failed"},
		{ID: "new-done", Timestamp: time.Now(), Status: "completed"},
	}
	for _, sub := range rows {
		sub.ID = prefix + sub.ID
		sub.Path = "/api/forms/" + prefix + "contact"
		sub.Data = []byte(`{"name":"Ada","cv":[{"data":"aGVsbG8="}]}`)
		if err := st.CreateFormSubmission(ctx, sub); err != nil {
			t.Fatalf("CreateFormSubmission(%s): %v", sub.ID, err)
		}
	}

	n, err := st.PurgeCompletedFormSubmissions(ctx, cutoff, 2)
	if err != nil {
		t.Fatalf("PurgeCompletedFormSubmissions: %v", err)
	}
	if n != 2 {
		t.Fatalf("first batch deleted %d, want the limit of 2", n)
	}
	if _, err := st.GetFormSubmission(ctx, prefix+"old-done-3"); err != nil {
		t.Errorf("the batch must take the oldest first, but old-done-3 is gone: %v", err)
	}

	n, err = st.PurgeCompletedFormSubmissions(ctx, cutoff, 2)
	if err != nil {
		t.Fatalf("PurgeCompletedFormSubmissions: %v", err)
	}
	if n != 1 {
		t.Errorf("second batch deleted %d, want the 1 that was left", n)
	}
	if n, _ := st.PurgeCompletedFormSubmissions(ctx, cutoff, 2); n != 0 {
		t.Errorf("a third batch deleted %d, want 0", n)
	}

	left, _, err := st.ListFormSubmissions(ctx, storage.FormSubmissionFilter{Path: "/api/forms/" + prefix + "contact"})
	if err != nil {
		t.Fatalf("ListFormSubmissions: %v", err)
	}
	got := map[string]bool{}
	for _, s := range left {
		got[s.ID] = true
	}
	for _, id := range []string{"old-pending", "old-processing", "old-failed", "new-done"} {
		if !got[prefix+id] {
			t.Errorf("%s was deleted; only completed submissions past the window may go", id)
		}
	}
	if len(got) != 4 {
		t.Errorf("submissions left = %v, want exactly the four that must stay", got)
	}
}

func TestPurgingFormSubmissionsTakesOnlyCompletedOnesPastTheWindow(t *testing.T) {
	checkFormSubmissionPurge(t, newRetentionStorage(t), "")
}

// A limit of zero or less deletes nothing rather than everything.
func TestPurgingFormSubmissionsWithNoLimitDeletesNothing(t *testing.T) {
	st := newRetentionStorage(t)
	ctx := t.Context()
	if err := st.CreateFormSubmission(ctx, storage.FormSubmission{ID: "s1", Timestamp: time.Now().AddDate(-1, 0, 0), Status: "completed"}); err != nil {
		t.Fatal(err)
	}
	n, err := st.PurgeCompletedFormSubmissions(ctx, time.Now(), 0)
	if err != nil || n != 0 {
		t.Fatalf("PurgeCompletedFormSubmissions(limit 0) = %d, %v, want 0, nil", n, err)
	}
}

// PostgreSQL compares a bound timestamp as one, and needs an alias on the
// derived table the batch is chosen from.
func TestPurgingFormSubmissionsOnPostgres(t *testing.T) {
	dsn := os.Getenv("POSTGRES_DSN")
	if os.Getenv("HERMOD_INTEGRATION") != "1" || dsn == "" {
		t.Skip("integration: set HERMOD_INTEGRATION=1 and POSTGRES_DSN to enable")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("opening %s: %v", dsn, err)
	}
	t.Cleanup(func() { _ = db.Close() })
	st := NewSQLStorage(db, "pgx", WithDSN(dsn)).(*sqlStorage)
	if err := st.Init(t.Context()); err != nil {
		t.Fatal(err)
	}
	// Unique per run, as the database outlives the test; the cutoff is a month
	// back, so rows of earlier runs are all already purged or kept by status.
	checkFormSubmissionPurge(t, st, fmt.Sprintf("fs%d-", time.Now().UnixNano()))
}

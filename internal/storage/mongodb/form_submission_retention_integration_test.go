// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

//go:build integration
// +build integration

package mongodb

import (
	"fmt"
	"testing"
	"time"

	"github.com/gsoultan/hermod/internal/storage"
)

// Form submission retention on a live MongoDB, as internal/storage/sql covers
// it for the SQL stores: only completed submissions past the window go,
// oldest first, at most the limit at a time.
func TestMongoPurgesOnlyCompletedFormSubmissions(t *testing.T) {
	s, _ := newTraceMongo(t)
	ms := s.(*mongoStorage)
	ctx := t.Context()
	old := time.Now().Add(-40 * 24 * time.Hour)
	path := fmt.Sprintf("/api/forms/fs%d", time.Now().UnixNano())

	for _, sub := range []storage.FormSubmission{
		{ID: "old-done-1", Timestamp: old, Status: "completed"},
		{ID: "old-done-2", Timestamp: old.Add(time.Minute), Status: "completed"},
		{ID: "old-done-3", Timestamp: old.Add(2 * time.Minute), Status: "completed"},
		{ID: "old-pending", Timestamp: old, Status: "pending"},
		{ID: "old-processing", Timestamp: old, Status: "processing"},
		{ID: "new-done", Timestamp: time.Now(), Status: "completed"},
	} {
		sub.Path = path
		if err := s.CreateFormSubmission(ctx, sub); err != nil {
			t.Fatalf("CreateFormSubmission(%s): %v", sub.ID, err)
		}
	}

	cutoff := time.Now().Add(-30 * 24 * time.Hour)
	if n, err := ms.PurgeCompletedFormSubmissions(ctx, cutoff, 2); err != nil || n != 2 {
		t.Fatalf("first batch = %d, %v, want 2, nil", n, err)
	}
	if _, err := s.GetFormSubmission(ctx, "old-done-3"); err != nil {
		t.Errorf("the batch must take the oldest first, but old-done-3 is gone: %v", err)
	}
	if n, err := ms.PurgeCompletedFormSubmissions(ctx, cutoff, 2); err != nil || n != 1 {
		t.Fatalf("second batch = %d, %v, want 1, nil", n, err)
	}

	left, _, err := s.ListFormSubmissions(ctx, storage.FormSubmissionFilter{Path: path})
	if err != nil {
		t.Fatalf("ListFormSubmissions: %v", err)
	}
	got := map[string]bool{}
	for _, sub := range left {
		got[sub.ID] = true
	}
	if len(got) != 3 || !got["old-pending"] || !got["old-processing"] || !got["new-done"] {
		t.Errorf("submissions left = %v, want old-pending, old-processing and new-done", got)
	}
}

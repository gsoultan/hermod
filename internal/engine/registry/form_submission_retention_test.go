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
	"testing"
	"time"
)

// --- Form submissions were never deleted --------------------------------------
//
// Every answer a form receives is saved in form_submissions, uploaded files
// included as base64. The form source marks a row completed once its workflow
// has acknowledged it, and nothing ever deleted one, so the platform database
// kept every uploaded file for good.

type formRetentionStorage struct {
	retentionStorage

	settings string
	// left is how many completed submissions past the window the store holds.
	left int64
	err  error

	mu      sync.Mutex
	befores []time.Time
	limits  []int
}

func (s *formRetentionStorage) GetSetting(_ context.Context, key string) (string, error) {
	if key == "notification_settings" {
		return s.settings, nil
	}
	return "", nil
}

func (s *formRetentionStorage) PurgeCompletedFormSubmissions(_ context.Context, before time.Time, limit int) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.befores = append(s.befores, before)
	s.limits = append(s.limits, limit)
	if s.err != nil {
		return 0, s.err
	}
	n := min(s.left, int64(limit))
	s.left -= n
	return n, nil
}

func (s *formRetentionStorage) calls() []time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]time.Time(nil), s.befores...)
}

func newFormRetentionRegistry(t *testing.T, store *formRetentionStorage) *Registry {
	t.Helper()
	reg := newRetentionRegistry(t, &store.retentionStorage)
	reg.storage = store
	reg.logStorage = store
	return reg
}

// Nothing saved, or a value that is not a number of days, keeps 30 days. A
// malformed setting must never become "delete everything" or "keep forever".
func TestPurgeRetention_FormSubmissionsDefaultToThirtyDays(t *testing.T) {
	for _, settings := range []string{"", "{}", `{"form_submission_retention_days":"x"}`, `{"form_submission_retention_days":-4}`, "not json"} {
		t.Run(settings, func(t *testing.T) {
			store := &formRetentionStorage{settings: settings, left: 1}
			newFormRetentionRegistry(t, store).purgeRetention()

			got := store.calls()
			if len(got) == 0 {
				t.Fatal("completed form submissions were not purged")
			}
			if !near(time.Since(got[0]), 30*24*time.Hour) {
				t.Errorf("purged submissions older than %v, want 30 days", time.Since(got[0]))
			}
		})
	}
}

func TestPurgeRetention_FormSubmissionsFollowTheSetting(t *testing.T) {
	store := &formRetentionStorage{settings: `{"logs_retention_days":3,"form_submission_retention_days":7}`, left: 1}
	newFormRetentionRegistry(t, store).purgeRetention()

	got := store.calls()
	if len(got) == 0 || !near(time.Since(got[0]), 7*24*time.Hour) {
		t.Fatalf("purge cutoffs = %v, want one 7 days back", got)
	}
}

func TestPurgeRetention_FormSubmissionRetentionZeroKeepsThem(t *testing.T) {
	store := &formRetentionStorage{settings: `{"form_submission_retention_days":0}`, left: 5}
	newFormRetentionRegistry(t, store).purgeRetention()

	if got := store.calls(); len(got) != 0 {
		t.Errorf("0 means keep submissions forever, but the sweep purged %d times", len(got))
	}
}

// Each row can carry megabytes of uploads, so one statement deleting a
// backlog of them is one enormous transaction. The sweep deletes in batches
// until a batch comes back short.
func TestPurgeRetention_FormSubmissionsAreDeletedInBatches(t *testing.T) {
	store := &formRetentionStorage{left: 2*formSubmissionPurgeBatch + 3}
	newFormRetentionRegistry(t, store).purgeRetention()

	if n := len(store.calls()); n != 3 {
		t.Errorf("the sweep ran %d batches, want 3: two full and one short", n)
	}
	for _, l := range store.limits {
		if l != formSubmissionPurgeBatch {
			t.Errorf("a batch asked for %d rows, want %d", l, formSubmissionPurgeBatch)
		}
	}
	if store.left != 0 {
		t.Errorf("%d submissions were left behind", store.left)
	}
}

// A backlog bigger than one sweep may take is finished by the next ones: one
// hourly sweep must not hold the database for as long as the backlog takes.
func TestPurgeRetention_OneSweepDeletesABoundedNumberOfSubmissions(t *testing.T) {
	store := &formRetentionStorage{left: 1 << 40}
	newFormRetentionRegistry(t, store).purgeRetention()

	if n := len(store.calls()); n != formSubmissionPurgeMaxBatches {
		t.Errorf("the sweep ran %d batches, want it to stop at %d", n, formSubmissionPurgeMaxBatches)
	}
}

// A failing batch is logged and ends this sweep; it is not retried in a tight
// loop against a database that is already failing.
func TestPurgeRetention_AFailingFormSubmissionPurgeStopsTheSweep(t *testing.T) {
	store := &formRetentionStorage{left: 1000, err: errors.New("database is locked")}
	newFormRetentionRegistry(t, store).purgeRetention()

	if n := len(store.calls()); n != 1 {
		t.Errorf("the sweep tried %d batches after a failure, want 1", n)
	}
}

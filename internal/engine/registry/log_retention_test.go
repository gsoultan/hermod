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
	"sync"
	"testing"
	"time"

	"github.com/gsoultan/hermod/internal/storage"
)

// --- The Log Retention (Days) setting that nothing read -----------------------
//
// Settings > Platform offers "Log Retention (Days)": "0 means keep logs
// forever. Applies globally; workflows may override." It is saved with the
// notification settings, and the sweep never looked at it: every log was kept
// exactly 30 days, whatever the administrator chose.

type logRetentionStorage struct {
	retentionStorage

	settings string

	mu      sync.Mutex
	deletes []storage.LogFilter
}

func (s *logRetentionStorage) GetSetting(_ context.Context, key string) (string, error) {
	if key == "notification_settings" {
		return s.settings, nil
	}
	return "", nil
}

func (s *logRetentionStorage) DeleteLogs(_ context.Context, filter storage.LogFilter) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deletes = append(s.deletes, filter)
	return nil
}

// cutoffs maps a workflow id ("" for logs of no workflow) to the age the sweep
// deleted logs past.
func (s *logRetentionStorage) cutoffs() map[string]time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]time.Duration{}
	for _, f := range s.deletes {
		key := f.WorkflowID
		if f.WithoutWorkflow {
			key = ""
		}
		out[key] = time.Since(f.Until)
	}
	return out
}

func newLogRetentionRegistry(t *testing.T, store *logRetentionStorage) *Registry {
	t.Helper()
	reg := newRetentionRegistry(t, &store.retentionStorage)
	reg.storage = store
	reg.logStorage = store
	return reg
}

func near(got, want time.Duration) bool {
	return got > want-time.Minute && got < want+time.Minute
}

func TestPurgeRetention_LogsFollowTheGlobalSetting(t *testing.T) {
	days := 7
	store := &logRetentionStorage{
		settings: `{"base_url":"http://hermod","logs_retention_days":3}`,
		retentionStorage: retentionStorage{workflows: []storage.Workflow{
			{ID: "wf-default"},
			{ID: "wf-own", RetentionDays: &days},
		}},
	}
	reg := newLogRetentionRegistry(t, store)

	reg.purgeRetention()

	got := store.cutoffs()
	if !near(got["wf-default"], 3*24*time.Hour) {
		t.Errorf("a workflow with no window of its own kept logs %v, want the global 3 days", got["wf-default"])
	}
	if !near(got["wf-own"], 7*24*time.Hour) {
		t.Errorf("a workflow's own window must still win: kept %v, want 7 days", got["wf-own"])
	}
	if !near(got[""], 3*24*time.Hour) {
		t.Errorf("logs of no workflow kept %v, want the global 3 days", got[""])
	}
}

func TestPurgeRetention_GlobalLogRetentionZeroKeepsLogs(t *testing.T) {
	store := &logRetentionStorage{
		settings:         `{"logs_retention_days":0}`,
		retentionStorage: retentionStorage{workflows: []storage.Workflow{{ID: "wf-1"}}},
	}
	reg := newLogRetentionRegistry(t, store)

	reg.purgeRetention()

	if got := store.cutoffs(); len(got) != 0 {
		t.Errorf("0 means keep logs forever, but the sweep deleted: %v", got)
	}
}

// Nothing saved, or a value that is not a number of days, keeps the 30 days
// the sweep has always used. A malformed setting must never become "delete
// everything" or "keep everything".
func TestPurgeRetention_LogRetentionDefaultsToThirtyDays(t *testing.T) {
	for _, settings := range []string{"", "{}", `{"logs_retention_days":"x"}`, `{"logs_retention_days":-4}`, "not json"} {
		t.Run(settings, func(t *testing.T) {
			store := &logRetentionStorage{
				settings:         settings,
				retentionStorage: retentionStorage{workflows: []storage.Workflow{{ID: "wf-1"}}},
			}
			reg := newLogRetentionRegistry(t, store)

			reg.purgeRetention()

			got := store.cutoffs()
			if !near(got["wf-1"], 30*24*time.Hour) || !near(got[""], 30*24*time.Hour) {
				t.Errorf("kept %v, want 30 days for both", got)
			}
		})
	}
}

// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package pebble

// Every store Hermod wrote before it moved to caduceus's driver was made by
// Pebble v1 at its default format, format 1. Pebble v2, which the driver is
// built on, refuses that format outright, so without an upgrade an existing
// deployment would fail to start, or lose its logs, audit rows and traces to
// an operator clearing the folder. testdata/v1-store is such a store, written
// by Hermod's Pebble v1 code with three logs, two audit rows and one
// two-step trace, its writes still in the WAL as they were at shutdown.

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gsoultan/hermod/internal/storage"
)

func copyDir(t *testing.T, from, to string) {
	t.Helper()
	if err := os.MkdirAll(to, 0o755); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(from)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		src, err := os.Open(filepath.Join(from, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		dst, err := os.Create(filepath.Join(to, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.Copy(dst, src); err != nil {
			t.Fatal(err)
		}
		_ = src.Close()
		if err := dst.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOpensAStoreWrittenByPebbleV1(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "store")
	copyDir(t, filepath.Join("testdata", "v1-store"), dir)
	ctx := context.Background()

	for open := range 2 { // the second open finds it upgraded already
		s, err := NewPebbleStorage(dir)
		if err != nil {
			t.Fatalf("open %d: %v", open+1, err)
		}
		logs, total, err := s.ListLogs(ctx, storage.LogFilter{})
		if err != nil || total != 3 {
			t.Fatalf("open %d: %d logs, %v; want 3", open+1, total, err)
		}
		if logs[0].ID != "log-3" || logs[2].ID != "log-1" {
			t.Fatalf("open %d: logs not newest first: %s .. %s", open+1, logs[0].ID, logs[2].ID)
		}
		if _, total, err := s.ListAuditLogs(ctx, storage.AuditFilter{}); err != nil || total != 2 {
			t.Fatalf("open %d: %d audit rows, %v; want 2", open+1, total, err)
		}
		trace, err := s.GetMessageTrace(ctx, "wf-1", "msg-1")
		if err != nil || len(trace.Steps) != 2 || trace.Steps[1].After["status"] != "shipped" {
			t.Fatalf("open %d: trace %+v, %v", open+1, trace, err)
		}
		if err := s.(*pebbleStorage).Close(); err != nil {
			t.Fatalf("open %d: close: %v", open+1, err)
		}
	}
}

// caduceus's driver refuses to close under an open batch or iterator, where
// Pebble's own Close went ahead. Several of these paths used to leave their
// batch open, so each is run here and the store must still close cleanly.
func TestEveryPathReleasesWhatItOpens(t *testing.T) {
	s, err := NewPebbleStorage(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	recordTrace(t, s, "wf", "m1", map[string]any{"a": 1})
	steps := map[string]func() error{
		"CreateLogs":   func() error { return s.CreateLogs(ctx, []storage.Log{{Message: "x"}}) },
		"DeleteLogs":   func() error { return s.DeleteLogs(ctx, storage.LogFilter{Level: "DEBUG"}) },
		"ListLogs":     func() error { _, _, err := s.ListLogs(ctx, storage.LogFilter{}); return err },
		"ListAudit":    func() error { _, _, err := s.ListAuditLogs(ctx, storage.AuditFilter{}); return err },
		"ListTraces":   func() error { _, err := s.ListMessageTraces(ctx, "wf", storage.TraceFilter{}); return err },
		"PurgeTraces":  func() error { return s.PurgeMessageTraces(ctx, storage.TraceRetention{}) },
		"DeleteTraces": func() error { return s.DeleteWorkflowMessageTraces(ctx, "other") },
		"PurgeVHost": func() error {
			return s.(*pebbleStorage).PurgeAuditLogsForVHost(ctx, "/", time.Now())
		},
	}
	for name, step := range steps {
		if err := step(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if err := s.(*pebbleStorage).Close(); err != nil {
		t.Fatalf("close after every path: %v", err)
	}
}

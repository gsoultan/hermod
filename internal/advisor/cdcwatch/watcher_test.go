// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package cdcwatch

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gsoultan/hermod/internal/storage"
)

type fakeStore struct {
	sources   []storage.Source
	workflows []storage.Workflow
	settings  string
}

func (f *fakeStore) ListSources(context.Context, storage.CommonFilter) ([]storage.Source, int, error) {
	return f.sources, len(f.sources), nil
}
func (f *fakeStore) ListWorkflows(context.Context, storage.CommonFilter) ([]storage.Workflow, int, error) {
	return f.workflows, len(f.workflows), nil
}
func (f *fakeStore) GetSetting(context.Context, string) (string, error) { return f.settings, nil }

type sentAlert struct{ level, title, message string }

type rig struct {
	store  *fakeStore
	w      *Watcher
	mu     sync.Mutex
	checks map[string]int // connection string -> checks
	report func(conn string) (Report, error)
	alerts []sentAlert
	clock  time.Time
}

func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{store: &fakeStore{}, checks: map[string]int{}, clock: now}
	r.w = NewWatcher(Deps{
		Store: func() Store { return r.store },
		Locate: func(_ context.Context, src storage.Source) (string, string, error) {
			if src.Config["broken"] == "true" {
				return "", "", errors.New("secret missing")
			}
			return map[string]string{"postgres": "pgx", "mssql": "sqlserver", "mysql": "mysql", "mongodb": "mongodb", "oracle": "oracle"}[src.Type], src.Config["conn"], nil
		},
		Check: func(_ context.Context, _ string, conn string, _ Input) (Report, error) {
			r.mu.Lock()
			r.checks[conn]++
			r.mu.Unlock()
			return r.report(conn)
		},
		Alert: func(_ context.Context, level, title, message string) {
			r.mu.Lock()
			r.alerts = append(r.alerts, sentAlert{level, title, message})
			r.mu.Unlock()
		},
		BaseURL: func(context.Context) string { return "https://hermod.example" },
		Now:     func() time.Time { return r.clock },
	})
	return r
}

func pgSource(id, name, vhost, conn string) storage.Source {
	return storage.Source{ID: id, Name: name, Type: "postgres", VHost: vhost, Config: map[string]string{"conn": conn}}
}

func unreadSlotReport(status Status) Report {
	return Report{Engine: EnginePostgres, Holders: []Holder{{Kind: KindLogicalSlot, Name: "debezium_orders",
		State: StateUnread, Status: status, Alert: true, HeldBytes: 38 * gb, Reason: "No program has read this slot for 9 days.",
		Fix: "SELECT pg_drop_replication_slot('debezium_orders');", Caution: "Dropping it is permanent."}}}
}

// One database, two sources: checked once, reported once, naming both.
func TestWatcherChecksEachDatabaseOnce(t *testing.T) {
	r := newRig(t)
	r.store.sources = []storage.Source{
		pgSource("a", "orders-db", "team-a", "postgres://u:p@db:5432/orders"),
		pgSource("b", "orders-replica-name", "team-b", "host=db port=5432 dbname=orders user=x"),
		{ID: "k", Name: "events", Type: "kafka"},
	}
	r.report = func(string) (Report, error) { return Report{Engine: EnginePostgres}, nil }
	r.w.Scan(t.Context())
	if total := r.checks["postgres://u:p@db:5432/orders"] + r.checks["host=db port=5432 dbname=orders user=x"]; total != 1 {
		t.Fatalf("checked %d times", total)
	}
	entries := r.w.Latest(func(string) bool { return true })
	if len(entries) != 1 || len(entries[0].Sources) != 2 {
		t.Fatalf("entries %+v", entries)
	}
	if strings.Contains(entries[0].Key, "u:p") {
		t.Errorf("credentials in the key: %q", entries[0].Key)
	}
}

// An alert goes out when a problem appears, not again while it stays the
// same, again when it gets worse, and once more when it clears.
func TestWatcherAlertsOnChangesOnly(t *testing.T) {
	r := newRig(t)
	r.store.sources = []storage.Source{pgSource("a", "orders-db", "", "postgres://db/orders")}
	status := StatusWarn
	cleared := false
	r.report = func(string) (Report, error) {
		if cleared {
			return Report{Engine: EnginePostgres}, nil
		}
		return unreadSlotReport(status), nil
	}
	r.w.Scan(t.Context())
	r.w.Scan(t.Context())
	if len(r.alerts) != 1 {
		t.Fatalf("%d alerts after two scans of the same problem", len(r.alerts))
	}
	a := r.alerts[0]
	for _, want := range []string{"orders-db", "nobody reads"} {
		if !strings.Contains(a.title, want) {
			t.Errorf("title %q lacks %q", a.title, want)
		}
	}
	for _, want := range []string{"9 days", "pg_drop_replication_slot", "permanent", "https://hermod.example/sources/a/edit?tab=diagnosis"} {
		if !strings.Contains(a.message, want) {
			t.Errorf("message lacks %q: %q", want, a.message)
		}
	}
	status = StatusErr
	r.w.Scan(t.Context())
	if len(r.alerts) != 2 || r.alerts[1].level != "ERROR" {
		t.Fatalf("worse: %+v", r.alerts)
	}
	cleared = true
	r.w.Scan(t.Context())
	if len(r.alerts) != 3 || !strings.Contains(r.alerts[2].title, "no longer") || r.alerts[2].level != "INFO" {
		t.Fatalf("cleared: %+v", r.alerts)
	}
	r.w.Scan(t.Context())
	if len(r.alerts) != 3 {
		t.Fatalf("cleared twice: %d", len(r.alerts))
	}
}

func TestWatcherOffChecksNothing(t *testing.T) {
	r := newRig(t)
	r.store.settings = `{"off":true}`
	r.store.sources = []storage.Source{pgSource("a", "orders-db", "", "postgres://db/orders")}
	r.report = func(string) (Report, error) { return unreadSlotReport(StatusErr), nil }
	r.w.Scan(t.Context())
	if len(r.checks) != 0 || len(r.alerts) != 0 || len(r.w.Latest(func(string) bool { return true })) != 0 {
		t.Fatalf("checks %v alerts %v", r.checks, r.alerts)
	}
}

func TestWatcherShowsOnlyVisibleSources(t *testing.T) {
	r := newRig(t)
	r.store.sources = []storage.Source{
		pgSource("a", "orders-db", "team-a", "postgres://db/orders"),
		pgSource("b", "billing", "team-b", "postgres://db/billing"),
		pgSource("c", "orders-b", "team-b", "postgres://db/orders"),
	}
	r.report = func(string) (Report, error) { return unreadSlotReport(StatusWarn), nil }
	r.w.Scan(t.Context())
	got := r.w.Latest(func(v string) bool { return v == "team-a" })
	if len(got) != 1 || len(got[0].Sources) != 1 || got[0].Sources[0].ID != "a" {
		t.Fatalf("team-a sees %+v", got)
	}
}

// A database that does not answer, or a source whose secret is missing, is
// reported as such and does not stop the others being checked.
func TestWatcherKeepsGoingPastAFailure(t *testing.T) {
	r := newRig(t)
	broken := pgSource("x", "broken", "", "postgres://db/x")
	broken.Config["broken"] = "true"
	r.store.sources = []storage.Source{broken, pgSource("down", "down", "", "postgres://down/db"), pgSource("a", "ok", "", "postgres://db/orders")}
	r.report = func(conn string) (Report, error) {
		if strings.Contains(conn, "down") {
			return Report{}, errors.New("connection refused")
		}
		return Report{Engine: EnginePostgres}, nil
	}
	r.w.Scan(t.Context())
	errs := 0
	for _, e := range r.w.Latest(func(string) bool { return true }) {
		if e.Error != "" {
			errs++
		}
	}
	if errs != 2 || r.checks["postgres://db/orders"] != 1 {
		t.Fatalf("errors %d checks %v", errs, r.checks)
	}
}

// PostgreSQL before 17 does not say since when a slot is unread; the
// watcher remembers when it first saw it so, and forgets when it is read.
func TestWatcherRemembersSinceWhenASlotIsUnread(t *testing.T) {
	r := newRig(t)
	r.store.sources = []storage.Source{pgSource("a", "orders-db", "", "postgres://db/orders")}
	var seen []time.Time
	reading := false
	r.w.deps.Check = func(_ context.Context, _ string, _ string, in Input) (Report, error) {
		seen = append(seen, in.InactiveSince["s"])
		st := StateIdle
		if reading {
			st = StateReading
		}
		return Report{Engine: EnginePostgres, Holders: []Holder{{Kind: KindLogicalSlot, Name: "s", State: st}}}, nil
	}
	r.w.Scan(t.Context())
	first := r.clock
	r.clock = r.clock.Add(10 * time.Minute)
	r.w.Scan(t.Context())
	reading = true
	r.w.Scan(t.Context())
	r.w.Scan(t.Context())
	if !seen[0].IsZero() || !seen[1].Equal(first) || !seen[2].Equal(first) || !seen[3].IsZero() {
		t.Fatalf("inactive since per scan: %v", seen)
	}
}

func TestSettingsDefaultsAndBounds(t *testing.T) {
	if got := (Settings{}).Filled(); got.StaleMinutes != 60 || got.WarnGB != 10 || got.IntervalMinutes != 5 || got.Off {
		t.Fatalf("defaults %+v", got)
	}
	if got := (Settings{IntervalMinutes: 100000}).Interval(); got != 24*time.Hour {
		t.Fatalf("interval %s", got)
	}
	if got := LoadSettings(t.Context(), &fakeStore{settings: "{"}); got != (Settings{}) {
		t.Fatalf("unreadable settings %+v", got)
	}
}

// When a place that was warned about is lost, "no longer a problem" would be
// the opposite of what happened.
func TestWatcherSaysWhenAPlaceWasLost(t *testing.T) {
	r := newRig(t)
	r.store.sources = []storage.Source{{ID: "a", Name: "orders-db", Type: "mysql", Config: map[string]string{"conn": "u@tcp(db:3306)/x"}}}
	h := Holder{Kind: KindFlowPlace, Name: "orders-db", State: StateAtRisk, Status: StatusErr, Alert: true, LeftSeconds: 60}
	r.report = func(string) (Report, error) { return Report{Engine: EngineMySQL, Holders: []Holder{h}}, nil }
	r.w.Scan(t.Context())
	h.State, h.Alert, h.LeftSeconds = StateLost, false, -1
	r.w.Scan(t.Context())
	r.w.Scan(t.Context())
	if len(r.alerts) != 2 || r.alerts[1].level != "ERROR" || !strings.Contains(r.alerts[1].title, "were deleted before they were read") {
		t.Fatalf("alerts %+v", r.alerts)
	}
}

// A source that polls has nothing in the change log, so its database is not
// connected to for it.
func TestWatcherLeavesPollingSourcesAlone(t *testing.T) {
	r := newRig(t)
	r.store.sources = []storage.Source{
		{ID: "a", Name: "erp", Type: "oracle", Config: map[string]string{"conn": "oracle://db/ERP"}},
		{ID: "b", Name: "shop", Type: "mongodb", Config: map[string]string{"conn": "mongodb://db", "use_cdc": "false"}},
	}
	r.report = func(string) (Report, error) { return Report{}, nil }
	r.w.Scan(t.Context())
	if len(r.checks) != 0 {
		t.Fatalf("checked %v", r.checks)
	}
	e, err := r.w.CheckSource(t.Context(), r.store.sources[0])
	if err != nil || e.Report == nil || len(e.Report.Notes) == 0 || len(r.checks) != 0 {
		t.Fatalf("on demand: %+v, %v, checks %v", e, err, r.checks)
	}
}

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
	"strings"
	"testing"
	"time"
)

const gb = int64(1) << 30

var now = time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)

func pgIn(owners Owners) Input {
	return Input{Owners: owners, Thresholds: DefaultThresholds(), Now: now}
}

func holderNamed(t *testing.T, r Report, name string) Holder {
	t.Helper()
	for _, h := range r.Holders {
		if h.Name == name {
			return h
		}
	}
	t.Fatalf("no holder %q in %+v", name, r.Holders)
	return Holder{}
}

func inactiveFor(d time.Duration) float64 { return d.Seconds() }

// The scenario the feature exists for: another program made a slot and
// stopped reading it. PostgreSQL keeps every WAL file since, for every
// database on the server, until the disk is full.
func TestPostgresSlotNobodyReadsIsAProblemWhateverMadeIt(t *testing.T) {
	s := pgSnapshot{MaxSlotWALKeep: 50 * gb, Slots: []pgSlot{{
		Name: "debezium_orders", Type: "logical", Plugin: "pgoutput", Database: "orders",
		WALStatus: "extended", HeldBytes: 38 * gb, InactiveSeconds: inactiveFor(9 * 24 * time.Hour),
	}}}
	h := holderNamed(t, assessPostgres(s, pgIn(Owners{})), "debezium_orders")
	if h.State != StateUnread || h.Status != StatusErr || !h.Alert {
		t.Fatalf("state %s status %s alert %v, want unread/err/alert", h.State, h.Status, h.Alert)
	}
	if h.Hermod {
		t.Error("a slot Hermod did not make and does not use was called Hermod's")
	}
	if h.Fix != "SELECT pg_drop_replication_slot('debezium_orders');" {
		t.Errorf("fix = %q", h.Fix)
	}
	if !strings.Contains(h.Reason, "9 days") {
		t.Errorf("reason does not say how long: %q", h.Reason)
	}
	if !strings.Contains(h.Caution, "permanent") {
		t.Errorf("dropping another program's slot needs a warning: %q", h.Caution)
	}
}

// Every Hermod slot is persistent, so deleting the flow (or the source)
// leaves the slot behind holding WAL with nothing that will ever read it.
func TestPostgresHermodSlotLeftBehindByADeletedFlow(t *testing.T) {
	s := pgSnapshot{Slots: []pgSlot{{Name: "hermod_slot_old", Type: "logical", Plugin: "pgoutput",
		WALStatus: "reserved", HeldBytes: 200 << 20, InactiveSeconds: inactiveFor(3 * time.Hour)}}}
	h := holderNamed(t, assessPostgres(s, pgIn(Owners{})), "hermod_slot_old")
	if !h.Hermod || !h.Orphan || h.State != StateUnread || h.Status != StatusWarn {
		t.Fatalf("got hermod=%v orphan=%v %s/%s, want a left-behind warning", h.Hermod, h.Orphan, h.State, h.Status)
	}
	if !strings.Contains(h.Caution, "Safe to drop") {
		t.Errorf("caution = %q", h.Caution)
	}
}

func TestPostgresSlotOfAStoppedFlowSaysStartTheFlow(t *testing.T) {
	owners := Owners{Slots: map[string][]Owner{"hermod_slot": {{SourceID: "s1", SourceName: "orders-db", WorkflowID: "w1", WorkflowName: "Orders to Warehouse"}}}}
	s := pgSnapshot{Slots: []pgSlot{{Name: "hermod_slot", Type: "logical", HeldBytes: gb, InactiveSeconds: inactiveFor(2 * time.Hour)}}}
	h := holderNamed(t, assessPostgres(s, pgIn(owners)), "hermod_slot")
	if h.Orphan || h.State != StateUnread || !strings.Contains(h.Reason, "Orders to Warehouse") {
		t.Fatalf("got orphan=%v state=%s reason=%q", h.Orphan, h.State, h.Reason)
	}
	if !strings.Contains(h.Caution, "Start") {
		t.Errorf("a stopped flow's slot should point at starting the flow: %q", h.Caution)
	}
}

// A slot is briefly inactive every time Hermod restarts a flow. That is not
// a slot nobody reads.
func TestPostgresSlotInactiveForAMomentIsFine(t *testing.T) {
	s := pgSnapshot{Slots: []pgSlot{{Name: "x", Type: "logical", HeldBytes: 10 << 20, InactiveSeconds: 40}}}
	h := holderNamed(t, assessPostgres(s, pgIn(Owners{})), "x")
	if h.Status != StatusOK || h.Alert {
		t.Fatalf("status %s alert %v, want ok and quiet", h.Status, h.Alert)
	}
}

// Before PostgreSQL 17 the server does not say since when a slot is
// inactive; the watcher remembers when it first saw it so.
func TestPostgresInactiveSinceComesFromTheWatcherBeforePG17(t *testing.T) {
	s := pgSnapshot{Slots: []pgSlot{{Name: "x", Type: "logical", HeldBytes: 10 << 20, InactiveSeconds: -1}}}
	in := pgIn(Owners{})
	in.InactiveSince = map[string]time.Time{"x": now.Add(-5 * time.Hour)}
	if h := holderNamed(t, assessPostgres(s, in), "x"); h.State != StateUnread {
		t.Fatalf("state %s, want unread after 5 hours", h.State)
	}
	in.InactiveSince = map[string]time.Time{"x": now.Add(-time.Minute)}
	if h := holderNamed(t, assessPostgres(s, in), "x"); h.Status != StatusOK {
		t.Fatalf("status %s, want ok a minute in", h.Status)
	}
}

func TestPostgresActiveSlotBehind(t *testing.T) {
	owners := Owners{Slots: map[string][]Owner{"hermod_slot": {{SourceID: "s1", WorkflowID: "w1", WorkflowName: "Orders", Active: true}}}}
	for _, tc := range []struct {
		name  string
		held  int64
		limit int64
		want  Status
	}{
		{"keeping up", 50 << 20, 0, StatusOK},
		{"over the warn size", 11 * gb, 0, StatusWarn},
		{"near the server's limit", 9 * gb, 10 * gb, StatusErr},
		{"half the server's limit", 6 * gb, 10 * gb, StatusWarn},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := pgSnapshot{MaxSlotWALKeep: tc.limit, Slots: []pgSlot{{Name: "hermod_slot", Type: "logical", Active: true, App: "hermod-cdc-db-hermod_slot-1-a", HeldBytes: tc.held}}}
			h := holderNamed(t, assessPostgres(s, pgIn(owners)), "hermod_slot")
			if h.Status != tc.want {
				t.Fatalf("status %s, want %s", h.Status, tc.want)
			}
			if tc.want != StatusOK && (h.State != StateBehind || h.Fix != "") {
				t.Errorf("a slot that is read but behind is not fixed by dropping it: state %s fix %q", h.State, h.Fix)
			}
		})
	}
}

// wal_status = lost: PostgreSQL removed WAL the slot needed (it passed
// max_slot_wal_keep_size). It can never be read again.
func TestPostgresInvalidatedSlot(t *testing.T) {
	s := pgSnapshot{Slots: []pgSlot{{Name: "old", Type: "logical", WALStatus: "lost", HeldBytes: -1, InactiveSeconds: 60}}}
	h := holderNamed(t, assessPostgres(s, pgIn(Owners{})), "old")
	if h.State != StateLost || h.Status != StatusErr || h.Fix == "" {
		t.Fatalf("got %s/%s fix %q", h.State, h.Status, h.Fix)
	}
}

func TestPostgresPhysicalStandbyStreamingIsFine(t *testing.T) {
	s := pgSnapshot{Slots: []pgSlot{{Name: "replica_eu", Type: "physical", Active: true, App: "walreceiver", HeldBytes: 48 << 20}}}
	h := holderNamed(t, assessPostgres(s, pgIn(Owners{})), "replica_eu")
	if h.Kind != KindPhysicalSlot || h.Status != StatusOK || h.Hermod {
		t.Fatalf("got %+v", h)
	}
}

func TestPostgresFixQuotesTheName(t *testing.T) {
	if got := dropSlotSQL("it's"); got != "SELECT pg_drop_replication_slot('it''s');" {
		t.Fatalf("got %q", got)
	}
}

func TestPostgresReportSummary(t *testing.T) {
	s := pgSnapshot{WALLevel: "logical", SlotsUsed: 2, MaxSlots: 10, Slots: []pgSlot{
		{Name: "a", Type: "logical", HeldBytes: 2 * gb, InactiveSeconds: inactiveFor(48 * time.Hour)},
		{Name: "b", Type: "logical", Active: true, HeldBytes: 12 * gb},
	}}
	r := assessPostgres(s, pgIn(Owners{}))
	if r.Engine != EnginePostgres || r.Unread != 1 || r.Behind != 1 || r.HeldBytes != 12*gb {
		t.Fatalf("summary %+v", r)
	}
	if r.Worst() != StatusWarn {
		t.Errorf("worst = %s", r.Worst())
	}
	if len(r.Notes) == 0 {
		t.Error("the settings that were checked are not reported")
	}
	// Problems first, so the one that fills the disk is on top.
	if r.Holders[0].Status == StatusOK {
		t.Errorf("order: %+v", r.Holders)
	}
}

// Every slot keeps WAL from its own restart point onward, so two slots hold
// the same files: the server keeps what the oldest one needs, not the sum.
// The summary used to add them up and showed 1.1 GB held when the slots
// held 826 MB and 312 MB of the same WAL.
func TestPostgresWALHeldIsTheOldestSlotsNotTheSum(t *testing.T) {
	s := pgSnapshot{Slots: []pgSlot{
		{Name: "debezium_orders", Type: "logical", HeldBytes: 826 << 20, InactiveSeconds: 600},
		{Name: "hermod_slot_old", Type: "logical", HeldBytes: 312 << 20, InactiveSeconds: 600},
	}}
	r := assessPostgres(s, Input{}.normalized())
	if r.HeldBytes != 826<<20 {
		t.Fatalf("HeldBytes = %d, want %d (the most any one slot holds)", r.HeldBytes, 826<<20)
	}
}

// Before PostgreSQL 17 the only clock is Hermod's own: when it first saw
// the slot unread. Right after Hermod restarts that is seconds ago, and the
// reason used to say "No program has read this slot for 19 seconds" about
// a slot nobody had read for days.
func TestPostgresUnreadTimeFromTheWatcherSaysSo(t *testing.T) {
	now := time.Now()
	s := pgSnapshot{MaxSlotWALKeep: gb, Slots: []pgSlot{{Name: "debezium_orders", Type: "logical", HeldBytes: 900 << 20, InactiveSeconds: -1}}}
	in := pgIn(Owners{})
	in.Now = now
	in.InactiveSince = map[string]time.Time{"debezium_orders": now.Add(-19 * time.Second)}
	h := assessPostgres(s, in).Holders[0]
	if !strings.HasPrefix(h.Reason, "No program has read this slot in the 19 seconds Hermod has watched it") {
		t.Fatalf("reason = %q", h.Reason)
	}
}

// PostgreSQL 18 invalidates a slot that nothing has read for
// idle_replication_slot_timeout. A flow stopped for longer than that comes
// back to a slot it can no longer read, so a stopped flow's slot must say
// how long it has left, and the notes must say the timeout is on.
func TestPostgresIdleSlotTimeoutSaysWhenTheSlotWillBeLost(t *testing.T) {
	s := pgSnapshot{WALLevel: "logical", IdleSlotTimeout: 24 * time.Hour, Slots: []pgSlot{{
		Name: "hermod_slot_orders", Type: "logical", Plugin: "pgoutput", WALStatus: "reserved",
		HeldBytes: gb, InactiveSeconds: inactiveFor(20 * time.Hour),
	}}}
	r := assessPostgres(s, pgIn(Owners{}))
	h := holderNamed(t, r, "hermod_slot_orders")
	if !strings.Contains(h.Reason, "idle_replication_slot_timeout") || !strings.Contains(h.Reason, "4 hours") {
		t.Errorf("reason does not say the slot is lost in 4 hours: %q", h.Reason)
	}
	if !slicesContain(r.Notes, "idle_replication_slot_timeout is 24 hours") {
		t.Errorf("notes do not mention the timeout: %q", r.Notes)
	}
}

func TestPostgresNoIdleSlotTimeoutSaysNothing(t *testing.T) {
	s := pgSnapshot{Slots: []pgSlot{{Name: "a", Type: "logical", HeldBytes: gb, InactiveSeconds: inactiveFor(20 * time.Hour)}}}
	r := assessPostgres(s, pgIn(Owners{}))
	if h := holderNamed(t, r, "a"); strings.Contains(h.Reason, "idle_replication_slot_timeout") {
		t.Errorf("reason mentions a timeout that is off: %q", h.Reason)
	}
}

func slicesContain(notes []string, part string) bool {
	for _, n := range notes {
		if strings.Contains(n, part) {
			return true
		}
	}
	return false
}

// A slot whose reader restarted a minute ago is fine even with the timeout on.
func TestPostgresIdleSlotTimeoutFarAwayIsNoAlert(t *testing.T) {
	s := pgSnapshot{IdleSlotTimeout: 24 * time.Hour, Slots: []pgSlot{{Name: "b", Type: "logical", HeldBytes: 1 << 20, InactiveSeconds: 30}}}
	if h := holderNamed(t, assessPostgres(s, pgIn(Owners{})), "b"); h.Status != StatusOK || h.Alert {
		t.Fatalf("status %s alert %v, want ok and no alert", h.Status, h.Alert)
	}
}

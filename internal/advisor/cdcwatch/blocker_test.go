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

// heldByTransaction is a slot whose reader confirmed nearly everything,
// while PostgreSQL still keeps WAL from the point a transaction began.
func heldByTransaction(held int64) pgSlot {
	return pgSlot{Name: "hermod_slot", Type: "logical", Active: true, App: "hermod-cdc-db-hermod_slot-1-a",
		HeldBytes: held, UnconfirmedBytes: 1 << 20, InactiveSeconds: -1}
}

func openTransaction() *pgTransaction {
	return &pgTransaction{PID: 4242, XID: "9001", User: "billing", App: "billing-api", Database: "orders",
		State: "idle in transaction", OpenSeconds: (3 * time.Hour).Seconds()}
}

// A transaction left open keeps every slot's restart point where it began,
// however fast the reader is. The report used to blame Hermod's sink for it,
// which sent people to look in the wrong place.
func TestPostgresSlotHeldByAnOpenTransactionNamesIt(t *testing.T) {
	s := pgSnapshot{Slots: []pgSlot{heldByTransaction(12 * gb)}, Oldest: openTransaction()}
	h := holderNamed(t, assessPostgres(s, pgIn(Owners{})), "hermod_slot")
	if h.State != StateBehind || h.Status != StatusWarn || !h.Alert {
		t.Fatalf("got %s/%s alert %v, want behind/warn/alert", h.State, h.Status, h.Alert)
	}
	if h.BlockedBy == nil || h.BlockedBy.PID != 4242 || h.BlockedBy.Kind != BlockerSession {
		t.Fatalf("blocked by %+v, want session 4242", h.BlockedBy)
	}
	for _, want := range []string{"4242", "billing-api", "orders", "3 hours", "idle in transaction", "12.0 GB"} {
		if !strings.Contains(h.Reason, want) {
			t.Errorf("reason lacks %q: %q", want, h.Reason)
		}
	}
	if strings.Contains(h.Reason, "sink") {
		t.Errorf("reason blames a sink: %q", h.Reason)
	}
	// The xid makes the command harmless once that transaction is over and
	// its process id belongs to another session.
	if want := "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE pid = 4242 AND backend_xid = '9001'::xid;"; h.Fix != want {
		t.Errorf("fix = %q, want %q", h.Fix, want)
	}
	if !strings.Contains(h.Caution, "rolls back") {
		t.Errorf("caution does not say the work is lost: %q", h.Caution)
	}
}

// A prepared transaction has no session, survives a restart and is the one
// people never find.
func TestPostgresSlotHeldByAPreparedTransaction(t *testing.T) {
	s := pgSnapshot{Slots: []pgSlot{heldByTransaction(12 * gb)}, Oldest: &pgTransaction{
		GID: "it's", XID: "9001", User: "app", Database: "orders", OpenSeconds: (50 * time.Hour).Seconds()}}
	h := holderNamed(t, assessPostgres(s, pgIn(Owners{})), "hermod_slot")
	if h.BlockedBy == nil || h.BlockedBy.Kind != BlockerPrepared {
		t.Fatalf("blocked by %+v, want the prepared transaction", h.BlockedBy)
	}
	if h.Fix != "ROLLBACK PREPARED 'it''s';" {
		t.Errorf("fix = %q", h.Fix)
	}
	if !strings.Contains(h.Caution, `"orders"`) || !strings.Contains(h.Caution, "COMMIT PREPARED") {
		t.Errorf("caution = %q", h.Caution)
	}
}

func TestPostgresTransactionIsNotBlamedWhenItIsNotTheReason(t *testing.T) {
	young := openTransaction()
	young.OpenSeconds = 5
	slow := heldByTransaction(12 * gb)
	slow.UnconfirmedBytes = 11 * gb
	unknown := heldByTransaction(12 * gb)
	unknown.UnconfirmedBytes = -1
	unread := heldByTransaction(12 * gb)
	unread.Active, unread.InactiveSeconds = false, inactiveFor(5*time.Hour)
	physical := heldByTransaction(12 * gb)
	physical.Type = "physical"
	for _, tc := range []struct {
		name string
		slot pgSlot
		tx   *pgTransaction
	}{
		{"the reader has not confirmed most of it", slow, openTransaction()},
		{"what the reader confirmed is unknown", unknown, openTransaction()},
		{"nothing reads the slot", unread, openTransaction()},
		{"a standby's slot does not wait for transactions", physical, openTransaction()},
		{"the transaction only just began", heldByTransaction(12 * gb), young},
		{"no transaction is open", heldByTransaction(12 * gb), nil},
		{"less than one WAL file is held", heldByTransaction(8 << 20), openTransaction()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := pgSnapshot{Slots: []pgSlot{tc.slot}, Oldest: tc.tx}
			if h := holderNamed(t, assessPostgres(s, pgIn(Owners{})), "hermod_slot"); h.BlockedBy != nil {
				t.Fatalf("blamed %+v", h.BlockedBy)
			}
		})
	}
}

// Under the alert size it is worth saying, not worth interrupting for.
func TestPostgresTransactionHoldingALittleIsSaidQuietly(t *testing.T) {
	s := pgSnapshot{Slots: []pgSlot{heldByTransaction(300 << 20)}, Oldest: openTransaction()}
	h := holderNamed(t, assessPostgres(s, pgIn(Owners{})), "hermod_slot")
	if h.Status != StatusOK || h.Alert || h.Fix != "" {
		t.Fatalf("status %s alert %v fix %q, want ok, quiet, no command", h.Status, h.Alert, h.Fix)
	}
	if h.BlockedBy == nil || !strings.Contains(h.Reason, "4242") {
		t.Errorf("the transaction is not named: %q", h.Reason)
	}
}

func TestPostgresTransactionNearTheServersLimitIsRed(t *testing.T) {
	s := pgSnapshot{MaxSlotWALKeep: 10 * gb, Slots: []pgSlot{heldByTransaction(9 * gb)}, Oldest: openTransaction()}
	h := holderNamed(t, assessPostgres(s, pgIn(Owners{})), "hermod_slot")
	if h.Status != StatusErr || !strings.Contains(h.Reason, "max_slot_wal_keep_size") {
		t.Fatalf("status %s reason %q", h.Status, h.Reason)
	}
}

// Without pg_read_all_stats PostgreSQL hides since when another role's
// transaction is open and what it does, but not that it is there.
func TestPostgresHiddenTransactionNamesTheGrant(t *testing.T) {
	s := pgSnapshot{Slots: []pgSlot{heldByTransaction(12 * gb)}, Oldest: &pgTransaction{
		PID: 4242, XID: "9001", User: "billing", Database: "orders", OpenSeconds: -1}}
	r := assessPostgres(s, pgIn(Owners{}))
	h := holderNamed(t, r, "hermod_slot")
	if h.BlockedBy == nil || h.BlockedBy.OpenSeconds != -1 {
		t.Fatalf("blocked by %+v", h.BlockedBy)
	}
	if strings.Contains(h.Reason, "second") || strings.Contains(h.Reason, ", .") {
		t.Errorf("reason makes up an age or leaves a hole: %q", h.Reason)
	}
	if !strings.Contains(r.Limited, "pg_read_all_stats") {
		t.Errorf("limited = %q", r.Limited)
	}
}

func TestHeadlineNamesTheTransaction(t *testing.T) {
	h := Holder{Kind: KindLogicalSlot, Name: "hermod_slot", State: StateBehind, HeldBytes: 12 * gb,
		BlockedBy: &Blocker{Kind: BlockerSession, PID: 4242}}
	if got, want := Headline("orders-db", h), "orders-db: an open transaction keeps 12.0 GB of change log"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package preflight

import (
	"strings"
	"testing"
)

func pgReady() pgFacts {
	return pgFacts{
		WALLevel: "logical", MaxSlots: 10, UsedSlots: 4, MaxSenders: 10, UsedSenders: 2,
		User: "hermod", CanReplicate: true,
		Tables: []pgTable{{Schema: "public", Name: "orders", Exists: true, HasKey: true, Identity: "d"}},
	}
}

func find(t *testing.T, r Report, title string) Check {
	t.Helper()
	for _, c := range r.Checks {
		if strings.Contains(c.Title, title) {
			return c
		}
	}
	t.Fatalf("no check titled %q in %+v", title, r.Checks)
	return Check{}
}

func TestAReadyPostgresServerPasses(t *testing.T) {
	r := assessPostgres(pgReady())
	if r.Blocking() {
		t.Errorf("a ready server blocks: %+v", r.Checks)
	}
	if c := find(t, r, "Free replication slots"); c.Status != OK || c.Detail != "4 of 10 in use" {
		t.Errorf("slots = %+v", c)
	}
}

// Each of these used to surface only when the flow started, as the raw
// error of a failed slot creation or START_REPLICATION.
func TestAPostgresServerNotSetUpForCDCIsRed(t *testing.T) {
	for _, tc := range []struct {
		name, title, fix string
		change           func(*pgFacts)
	}{
		{"wal_level", "wal_level is replica", "wal_level = logical", func(f *pgFacts) { f.WALLevel = "replica" }},
		{"slots used up", "No free replication slots", "max_replication_slots", func(f *pgFacts) { f.UsedSlots = 10 }},
		{"senders used up", "No free WAL senders", "max_wal_senders", func(f *pgFacts) { f.UsedSenders = 10 }},
		{"role", "hermod cannot replicate", `ALTER ROLE "hermod" WITH REPLICATION`, func(f *pgFacts) { f.CanReplicate = false }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := pgReady()
			tc.change(&f)
			r := assessPostgres(f)
			c := find(t, r, tc.title)
			if c.Status != Err || !strings.Contains(c.Fix, tc.fix) || !r.Blocking() {
				t.Errorf("check = %+v, blocking %v", c, r.Blocking())
			}
		})
	}
}

// Its own slot already holds a place, so a full server is no reason to stop.
func TestASlotThatAlreadyExistsNeedsNoFreeOne(t *testing.T) {
	f := pgReady()
	f.UsedSlots, f.UsedSenders, f.SlotExists = 10, 10, true
	if r := assessPostgres(f); r.Blocking() {
		t.Errorf("an existing slot blocks: %+v", r.Checks)
	}
}

// P6: publishing a table with no replica identity makes PostgreSQL refuse
// UPDATE and DELETE on it, for every application using the table.
func TestATableWithNoKeyIsRedBecauseItBreaksOtherApplications(t *testing.T) {
	f := pgReady()
	f.Tables = []pgTable{{Schema: "public", Name: "order_events", Exists: true, Identity: "d"}}
	c := find(t, assessPostgres(f), "public.order_events has no primary key")
	if c.Status != Err || !strings.Contains(c.Detail, "every application") ||
		c.Fix != `ALTER TABLE "public"."order_events" REPLICA IDENTITY FULL;` {
		t.Errorf("check = %+v", c)
	}
	f.Tables[0].Identity = "n"
	if c := find(t, assessPostgres(f), "order_events"); c.Status != Err {
		t.Errorf("REPLICA IDENTITY NOTHING = %+v", c)
	}
	f.Tables[0].Identity = "f"
	if r := assessPostgres(f); r.Blocking() {
		t.Errorf("REPLICA IDENTITY FULL without a key blocks: %+v", r.Checks)
	}
}

// P7: DEFAULT identity with a column stored out of line sends updates that
// do not touch that column without it.
func TestDefaultIdentityWithLargeColumnsWarnsOfPartialUpdates(t *testing.T) {
	f := pgReady()
	f.Tables[0].LargeColumns = []string{"notes", "payload"}
	c := find(t, assessPostgres(f), "public.orders sends partial updates")
	if c.Status != Warn || !strings.Contains(c.Detail, "notes, payload") || !strings.Contains(c.Fix, "REPLICA IDENTITY FULL") {
		t.Errorf("check = %+v", c)
	}
}

func TestAMissingTableIsRed(t *testing.T) {
	f := pgReady()
	f.Tables = []pgTable{{Schema: "public", Name: "ordrs"}}
	if c := find(t, assessPostgres(f), "public.ordrs does not exist"); c.Status != Err {
		t.Errorf("check = %+v", c)
	}
}

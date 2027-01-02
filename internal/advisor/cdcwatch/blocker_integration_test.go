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

package cdcwatch

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gsoultan/hermod/pkg/comm/source/postgres"
)

// pgCDC is a Hermod source streaming a table, the way a flow does.
type pgCDC struct {
	db    *sql.DB
	slot  string
	table string
}

func streamingSource(t *testing.T, name string) pgCDC {
	t.Helper()
	db := pgDB(t)
	c := pgCDC{db: db, slot: name + "_slot", table: name + "_t"}
	pub := name + "_pub"
	drop := func() {
		ctx := context.WithoutCancel(t.Context())
		_, _ = db.ExecContext(ctx, "SELECT pg_drop_replication_slot(slot_name) FROM pg_replication_slots WHERE slot_name = $1", c.slot)
		_, _ = db.ExecContext(ctx, "DROP PUBLICATION IF EXISTS "+pub)
		_, _ = db.ExecContext(ctx, "DROP TABLE IF EXISTS "+c.table)
	}
	drop()
	t.Cleanup(drop)
	c.exec(t, "CREATE TABLE "+c.table+" (id INT PRIMARY KEY)")

	src := postgres.NewPostgresSource(os.Getenv("CDCWATCH_PG_DSN"), c.slot, pub, []string{c.table}, true, "", time.Second)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			msg, err := src.Read(ctx)
			if err != nil {
				return
			}
			if msg != nil {
				_ = src.Ack(ctx, msg)
			}
		}
	}()
	t.Cleanup(func() { cancel(); _ = src.Close(); <-done })
	c.waitFor(t, "the slot is being read", func() bool {
		var active bool
		_ = db.QueryRowContext(t.Context(), "SELECT active FROM pg_replication_slots WHERE slot_name = $1", c.slot).Scan(&active)
		return active
	})
	return c
}

func (c pgCDC) exec(t *testing.T, query string) {
	t.Helper()
	if _, err := c.db.ExecContext(t.Context(), query); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

func (c pgCDC) waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(45 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("not within 45s: %s", what)
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// writeWAL writes about 30 MB in a table nothing publishes. The checkpoint
// makes PostgreSQL log which transactions run, which is what moves a slot's
// restart point, instead of waiting for it to do so by itself.
func (c pgCDC) writeWAL(t *testing.T) {
	t.Helper()
	c.exec(t, "CREATE TABLE "+c.table+"_fill AS SELECT g, repeat('x', 500) AS pad FROM generate_series(1, 50000) g")
	c.exec(t, "DROP TABLE "+c.table+"_fill")
	c.exec(t, "CHECKPOINT")
}

// check reads the server and judges it as if the open transaction had been
// open for an hour longer, so the test need not wait out longTransaction.
func (c pgCDC) check(t *testing.T, db *sql.DB) (pgSnapshot, Holder) {
	t.Helper()
	s, err := readPostgres(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	if s.Oldest != nil && !s.Oldest.hidden() {
		s.Oldest.OpenSeconds += 3600
	}
	return s, holderNamed(t, assessPostgres(s, Input{Thresholds: Thresholds{WarnBytes: walSegmentBytes}}), c.slot)
}

func (c pgCDC) openSession(t *testing.T, app, statement string) (*sql.Conn, int) {
	t.Helper()
	conn, err := c.db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	var pid int
	if err := conn.QueryRowContext(t.Context(), "SELECT pg_backend_pid()").Scan(&pid); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"SET application_name = '" + app + "'", "BEGIN", statement} {
		if _, err := conn.ExecContext(t.Context(), q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	return conn, pid
}

// The whole claim on a real server: Hermod reads and confirms, a session
// leaves a transaction open, and the slot keeps WAL because of it. The
// report names that session, and its own command frees the slot.
func TestPostgresNamesTheSessionThatHoldsASlotBack(t *testing.T) {
	c := streamingSource(t, "cdcwatch_it_held")
	// A reader in the same position that only reads: PostgreSQL does not
	// hold a slot for it, so it must not be named.
	_, reader := c.openSession(t, "report-tool", "SELECT count(*) FROM "+c.table)
	_, writer := c.openSession(t, "billing-api", "INSERT INTO "+c.table+" VALUES (1)")
	c.writeWAL(t)

	var h Holder
	c.waitFor(t, "the slot is reported as held by a transaction", func() bool {
		_, h = c.check(t, c.db)
		return h.BlockedBy != nil
	})
	if h.BlockedBy.PID != writer || h.BlockedBy.App != "billing-api" {
		t.Fatalf("blamed %+v, want session %d, and never the reading session %d", h.BlockedBy, writer, reader)
	}
	if h.State != StateBehind || !strings.Contains(h.Reason, "idle in transaction") {
		t.Errorf("state %s reason %q", h.State, h.Reason)
	}

	c.exec(t, h.Fix)
	c.waitFor(t, "the slot moves on once the transaction is over", func() bool {
		c.exec(t, "CHECKPOINT")
		_, h = c.check(t, c.db)
		return h.BlockedBy == nil && h.HeldBytes < walSegmentBytes
	})
}

// A prepared transaction holds every slot on the server back with no session
// to find it by.
func TestPostgresNamesThePreparedTransactionThatHoldsASlotBack(t *testing.T) {
	c := streamingSource(t, "cdcwatch_it_prep")
	var allowed int
	if err := c.db.QueryRowContext(t.Context(), "SELECT current_setting('max_prepared_transactions')::int").Scan(&allowed); err != nil {
		t.Fatal(err)
	}
	if allowed == 0 {
		t.Skip("max_prepared_transactions is 0")
	}
	const gid = "cdcwatch it's forgotten"
	_, _ = c.db.ExecContext(t.Context(), "ROLLBACK PREPARED "+sqlLiteral(gid))
	conn, _ := c.openSession(t, "batch", "INSERT INTO "+c.table+" VALUES (1)")
	if _, err := conn.ExecContext(t.Context(), "PREPARE TRANSACTION "+sqlLiteral(gid)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = c.db.ExecContext(context.WithoutCancel(t.Context()), "ROLLBACK PREPARED "+sqlLiteral(gid))
	})
	c.writeWAL(t)

	var h Holder
	c.waitFor(t, "the slot is reported as held by a transaction", func() bool {
		_, h = c.check(t, c.db)
		return h.BlockedBy != nil
	})
	if h.BlockedBy.Kind != BlockerPrepared || h.BlockedBy.GID != gid {
		t.Fatalf("blamed %+v, want prepared transaction %q", h.BlockedBy, gid)
	}
	c.exec(t, h.Fix)
}

// What a role without pg_read_all_stats is shown: the session, not since when.
func TestPostgresHiddenTransactionOnARealServer(t *testing.T) {
	c := streamingSource(t, "cdcwatch_it_hidden")
	const role = "cdcwatch_it_lowpriv"
	_, _ = c.db.ExecContext(t.Context(), "DROP ROLE IF EXISTS "+role)
	c.exec(t, "CREATE ROLE "+role)
	t.Cleanup(func() { _, _ = c.db.ExecContext(context.WithoutCancel(t.Context()), "DROP ROLE IF EXISTS "+role) })
	_, writer := c.openSession(t, "billing-api", "INSERT INTO "+c.table+" VALUES (1)")

	low, err := sql.Open("pgx", os.Getenv("CDCWATCH_PG_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = low.Close() })
	low.SetMaxOpenConns(1)
	if _, err := low.ExecContext(t.Context(), "SET ROLE "+role); err != nil {
		t.Fatal(err)
	}
	s, err := readPostgres(t.Context(), low)
	if err != nil {
		t.Fatal(err)
	}
	if s.Oldest == nil || s.Oldest.PID != writer || !s.Oldest.hidden() {
		t.Fatalf("oldest %+v, want session %d with its age hidden", s.Oldest, writer)
	}
	if !slices.ContainsFunc(s.Slots, func(sl pgSlot) bool { return sl.Name == c.slot && sl.UnconfirmedBytes >= 0 }) {
		t.Errorf("slots %s", fmt.Sprintf("%+v", s.Slots))
	}
}

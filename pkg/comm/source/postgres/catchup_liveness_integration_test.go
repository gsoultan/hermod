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

package postgres

import (
	"context"
	"testing"
	"time"
)

// A stream that is catching up on retained WAL must keep proving it is alive.
//
// While a walsender reads WAL it already has, it sends a keepalive only when
// the client has not replied for wal_sender_timeout/2, and Hermod replies every
// standbyMessageTimeout. So a catch-up through WAL that holds nothing for the
// flow's tables arrived as total silence, however long it took. Past the 90s
// stream-silence deadline the engine declared the stream dead and the
// supervisor rebuilt the workflow, which restarted decoding from the slot's
// restart_lsn and threw the progress away. With enough WAL retained the
// catch-up never finished: in production the slot sat in state "catchup"
// holding 12 GB, no rows arrived, and restarting the workflow changed nothing.
//
// A standby update that asks for a reply makes the walsender answer from
// inside the catch-up, so silence again means a stream that is not served.
//
// Run with:
//
//	HERMOD_INTEGRATION=1 \
//	POSTGRES_DSN='postgres://postgres:postgres@127.0.0.1:5432/hermod_it?sslmode=disable' \
//	go test -tags=integration -run TestACatchingUpStreamIsNotSilent ./pkg/comm/source/postgres/
func TestACatchingUpStreamIsNotSilent(t *testing.T) {
	f := newCDCFixture(t)
	noise := f.table + "_noise"
	mustExec(t, f.db, "DROP TABLE IF EXISTS "+noise)
	mustExec(t, f.db, "CREATE TABLE "+noise+" (id bigint, v text)")
	t.Cleanup(func() { mustExec(t, f.db, "DROP TABLE IF EXISTS "+noise) })

	// Create the slot, then stop reading so WAL builds up behind it.
	f.start(t, t.Context(), true)
	f.stop()

	// WAL for a table outside the publication: the catch-up decodes all of it
	// and sends the flow nothing.
	//
	// The transactions are kept below logical_decoding_work_mem. One that
	// spills is replayed whole inside a single step at its commit, and there
	// the walsender reads replies only every wal_sender_timeout/2: still
	// inside the 3x keepalive deadline, but longer than this test can wait on.
	for range 60 {
		mustExec(t, f.db, "INSERT INTO "+noise+" SELECT g, repeat('x', 200) FROM generate_series(1, 100000) g")
	}
	head := scalar(t, f.db, "SELECT pg_current_wal_lsn()::text")

	const interval = 250 * time.Millisecond
	f.beforeStart = func(src *PostgresSource) { src.standbyInterval = interval }
	f.start(t, t.Context(), true)

	started := time.Now()
	var longest time.Duration
	deadline := time.After(3 * time.Minute)
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-deadline:
			t.Fatalf("the stream did not catch up to %s within 3m; %s", head, f.why())
		case now := <-tick.C:
			if last := f.source.LastStreamActivity(); !last.IsZero() {
				longest = max(longest, now.Sub(last))
			}
			if !caughtUp(t, f, head) {
				continue
			}
			took := time.Since(started)
			if took < 8*interval {
				t.Skipf("catch-up took only %s, too short to tell a silent stream from a live one", took)
			}
			if limit := 4 * interval; longest > limit {
				t.Fatalf("the stream went %s without hearing from the server during a %s catch-up; "+
					"a live walsender must answer within about one standby interval (%s)", longest, took, interval)
			}
			t.Logf("caught up in %s, longest silence %s", took, longest)
			return
		}
	}
}

// caughtUp reports whether the slot has confirmed WAL up to head.
func caughtUp(t *testing.T, f *cdcFixture, head string) bool {
	t.Helper()
	var done bool
	err := f.db.QueryRowContext(context.Background(),
		`SELECT confirmed_flush_lsn >= $1::pg_lsn FROM pg_replication_slots WHERE slot_name = $2`,
		head, f.slot).Scan(&done)
	return err == nil && done
}

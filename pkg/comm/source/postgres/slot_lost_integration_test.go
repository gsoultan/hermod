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
	"database/sql"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
	_ "github.com/gsoultan/hermod/pkg/infra/pgdriver"
)

// A slot PostgreSQL invalidated because it fell behind max_slot_wal_keep_size
// can never stream again, and START_REPLICATION refused it on every retry,
// which the engine treated as a connection outage forever. The source must
// report the gap, and make the slot again only once a person accepts it.
//
// Needs a server started with max_slot_wal_keep_size small enough to lose a
// slot, for example -c max_slot_wal_keep_size=1MB -c max_wal_size=32MB.
func TestALostSlotIsReportedUntilAccepted(t *testing.T) {
	dsn := os.Getenv("POSTGRES_DSN")
	if os.Getenv("HERMOD_INTEGRATION") != "1" || dsn == "" {
		t.Skip("integration: set HERMOD_INTEGRATION=1 and POSTGRES_DSN to run")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open postgres: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if v := scalar(t, db, "SELECT current_setting('max_slot_wal_keep_size')"); v == "-1" {
		t.Skip("max_slot_wal_keep_size is unlimited, so no slot can be lost")
	}

	const table, slot, pub = "slot_lost_t", "slot_lost_slot", "slot_lost_pub"
	drop := func() {
		_, _ = db.ExecContext(context.Background(),
			"SELECT pg_drop_replication_slot($1) WHERE EXISTS "+
				"(SELECT 1 FROM pg_replication_slots WHERE slot_name = $1)", slot)
		_, _ = db.ExecContext(context.Background(), "DROP PUBLICATION IF EXISTS "+pub)
		_, _ = db.ExecContext(context.Background(), "DROP TABLE IF EXISTS "+table)
		_, _ = db.ExecContext(context.Background(), "DROP TABLE IF EXISTS slot_lost_filler")
	}
	drop()
	t.Cleanup(drop)
	mustExec(t, db, fmt.Sprintf(`CREATE TABLE %s (id INT PRIMARY KEY)`, table))
	mustExec(t, db, `CREATE TABLE slot_lost_filler (pad TEXT)`)

	open := func() *PostgresSource {
		return NewPostgresSource(dsn, slot, pub, []string{table}, true, "", time.Second)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()

	// Written once the source has made its slot, so the slot sees it.
	insertLater := func(id int) {
		go func() {
			time.Sleep(3 * time.Second)
			_, _ = db.ExecContext(context.Background(), fmt.Sprintf(`INSERT INTO %s VALUES (%d)`, table, id))
		}()
	}
	first := open()
	insertLater(1)
	msg, err := first.Read(ctx)
	if err != nil {
		t.Fatalf("first read: %v", err)
	}
	if err := first.Ack(ctx, msg); err != nil {
		t.Fatalf("ack: %v", err)
	}
	// Carried to the later sources as the registry carries it: saved
	// with the acknowledgement, restored on the next start.
	state := first.GetState()
	_ = first.Close()

	// Lost: written while the slot is down, then pushed out of the WAL.
	mustExec(t, db, fmt.Sprintf(`INSERT INTO %s VALUES (2)`, table))
	for scalar(t, db, "SELECT COALESCE(wal_status, '') FROM pg_replication_slots WHERE slot_name = '"+slot+"'") != "lost" {
		if ctx.Err() != nil {
			t.Fatal("could not make PostgreSQL invalidate the slot")
		}
		mustExec(t, db, `INSERT INTO slot_lost_filler SELECT repeat('x', 1000) FROM generate_series(1, 5000)`)
		mustExec(t, db, `SELECT pg_switch_wal()`)
		mustExec(t, db, `CHECKPOINT`)
	}

	second := open()
	second.SetState(state)
	_, err = second.Read(ctx)
	_ = second.Close()
	gap, ok := errors.AsType[*hermod.ChangesMissing](err)
	if !ok {
		t.Fatalf("reading from a lost slot returned %v, want ErrChangesMissing", err)
	}
	if gap.Engine != "postgres" || gap.LastRead == "" || gap.Key() != gap.LastRead {
		t.Errorf("gap = %+v", gap)
	}
	if n := scalar(t, db, "SELECT count(*) FROM pg_replication_slots WHERE slot_name = '"+slot+"'"); n != "1" {
		t.Fatalf("the lost slot was dropped before anyone accepted the gap (%s slots)", n)
	}

	third := open()
	third.SetState(state)
	third.SetAcceptedGap(gap.Key())
	t.Cleanup(func() { _ = third.Close() })
	insertLater(3)
	for {
		msg, err := third.Read(ctx)
		if err != nil {
			t.Fatalf("after the gap was accepted the source failed: %v", err)
		}
		if msg == nil || msg.Table() != table {
			continue
		}
		if row := decode(t, msg.After()); fmt.Sprint(row["id"]) != "3" {
			t.Errorf("after accepting the gap the first row was %v, want id 3", row)
		}
		return
	}
}

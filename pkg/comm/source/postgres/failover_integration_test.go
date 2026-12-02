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
	"strings"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
	_ "github.com/gsoultan/hermod/pkg/infra/pgdriver"
)

// After a failover the new primary has no logical slot unless it was made
// with failover = true (PostgreSQL 17+) and synchronised to the standby. The
// source saw no slot, created one at the new server's WAL head, and carried
// on: every change since its last confirmed position was skipped without a
// word. A persistent slot that was there before and is gone now is reported
// as missing changes, until a person accepts starting a new one.
//
// Dropping the slot stands in for the failover: what the source finds is the
// same, a slot it had used is not on the server.
func TestAVanishedSlotIsReportedUntilAccepted(t *testing.T) {
	dsn := os.Getenv("POSTGRES_DSN")
	if os.Getenv("HERMOD_INTEGRATION") != "1" || dsn == "" {
		t.Skip("integration: set HERMOD_INTEGRATION=1 and POSTGRES_DSN to run")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open postgres: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	const table, slot, pub = "slot_gone_t", "slot_gone_slot", "slot_gone_pub"
	dropSlot := func() {
		_, _ = db.ExecContext(context.Background(),
			"SELECT pg_drop_replication_slot($1) WHERE EXISTS "+
				"(SELECT 1 FROM pg_replication_slots WHERE slot_name = $1)", slot)
	}
	drop := func() {
		dropSlot()
		_, _ = db.ExecContext(context.Background(), "DROP PUBLICATION IF EXISTS "+pub)
		_, _ = db.ExecContext(context.Background(), "DROP TABLE IF EXISTS "+table)
	}
	drop()
	t.Cleanup(drop)
	mustExec(t, db, fmt.Sprintf(`CREATE TABLE %s (id INT PRIMARY KEY)`, table))

	open := func(state map[string]string) *PostgresSource {
		s := NewPostgresSource(dsn, slot, pub, []string{table}, true, "", time.Second)
		s.SetPersistentSlot(true)
		if state != nil {
			s.SetState(state)
		}
		return s
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()

	first := open(nil)
	go func() {
		time.Sleep(3 * time.Second)
		_, _ = db.ExecContext(context.Background(), fmt.Sprintf(`INSERT INTO %s VALUES (1)`, table))
	}()
	msg, err := first.Read(ctx)
	if err != nil {
		t.Fatalf("first read: %v", err)
	}
	if err := first.Ack(ctx, msg); err != nil {
		t.Fatalf("ack: %v", err)
	}
	state := first.GetState()
	_ = first.Close()
	if state["slot"] != slot || state["server"] == "" {
		t.Fatalf("state %v does not record the slot and the server", state)
	}

	dropInactiveSlot(t, db, slot)
	mustExec(t, db, fmt.Sprintf(`INSERT INTO %s VALUES (2)`, table))

	second := open(state)
	_, err = second.Read(ctx)
	_ = second.Close()
	gap, ok := errors.AsType[*hermod.ChangesMissing](err)
	if !ok || !errors.Is(err, hermod.ErrChangesMissing) {
		t.Fatalf("a vanished slot returned %v, want ErrChangesMissing", err)
	}
	if gap.Engine != "postgres" || !strings.Contains(gap.Cause, slot) || gap.Fix == "" {
		t.Errorf("gap = %+v", gap)
	}
	if n := scalar(t, db, "SELECT count(*) FROM pg_replication_slots WHERE slot_name = '"+slot+"'"); n != "0" {
		t.Fatalf("a new slot was made before anyone accepted the gap (%s slots)", n)
	}

	third := open(state)
	third.SetAcceptedGap(gap.Key())
	t.Cleanup(func() { _ = third.Close() })
	go func() {
		time.Sleep(3 * time.Second)
		_, _ = db.ExecContext(context.Background(), fmt.Sprintf(`INSERT INTO %s VALUES (3)`, table))
	}()
	for {
		msg, err := third.Read(ctx)
		if err != nil {
			t.Fatalf("after the gap was accepted the source failed: %v", err)
		}
		if msg != nil && msg.Table() == table {
			return
		}
	}
}

// dropInactiveSlot drops a slot once its walsender has gone. Close returns
// before the server notices the connection ended, and dropping a slot that is
// still active fails: the test then read on from a slot that never vanished.
func dropInactiveSlot(t *testing.T, db *sql.DB, slot string) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		_, err := db.ExecContext(t.Context(), "SELECT pg_drop_replication_slot($1)", slot)
		if err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("drop slot %s: %v", slot, err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

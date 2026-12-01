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

package mysql

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
)

// A restart whose binlog the server purged in the meantime used to fail with
// MySQL error 1236 ("Could not find first log file name"), which the engine
// retried as a connection outage forever: the flow showed reconnecting, and
// nothing said changes were gone or offered a way past. The source must stop
// with ErrChangesMissing, and carry on only from the position a person
// accepted.
func TestPurgedBinlogStopsTheSourceUntilAccepted(t *testing.T) {
	dsn, db, table := requireMySQL(t)

	first := NewMySQLSource(dsn, true)
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	if err := first.init(ctx); err != nil {
		t.Fatalf("init: %v", err)
	}
	time.Sleep(2 * time.Second)
	insertRow(t, db, table, 1, "delivered before the purge")
	for {
		msg, err := first.Read(ctx)
		if err != nil {
			t.Fatalf("reading the first row: %v", err)
		}
		if msg != nil && msg.Table() == table {
			if err := first.Ack(ctx, msg); err != nil {
				t.Fatalf("ack: %v", err)
			}
			break
		}
	}
	state := first.GetState()
	_ = first.Close()

	// Lost: written while the source was down, then purged with its file.
	insertRow(t, db, table, 2, "purged before it was read")
	if _, err := db.ExecContext(ctx, "FLUSH BINARY LOGS"); err != nil {
		t.Fatalf("flush: %v", err)
	}
	oldest := currentBinlog(t, db)
	// The server keeps a file a dump thread still has open, and the first
	// source's connection takes a moment to go, so purge until it is gone.
	for kept := ""; kept != oldest; {
		if ctx.Err() != nil {
			t.Fatalf("the server still keeps %s after purging to %s", kept, oldest)
		}
		if _, err := db.ExecContext(ctx, "PURGE BINARY LOGS TO '"+oldest+"'"); err != nil {
			t.Fatalf("purge: %v", err)
		}
		kept, _ = oldestBinlog(ctx, db)
		time.Sleep(200 * time.Millisecond)
	}
	insertRow(t, db, table, 3, "written after the purge")

	second := NewMySQLSource(dsn, true)
	second.SetState(state)
	t.Cleanup(func() { _ = second.Close() })
	_, err := second.Read(ctx)
	var gap *hermod.ChangesMissing
	if !errors.As(err, &gap) || !errors.Is(err, hermod.ErrChangesMissing) {
		t.Fatalf("a restart past a purged binlog returned %v, want ErrChangesMissing", err)
	}
	if gap.OldestKept != oldest+":4" || gap.LastRead != state["binlog_file"]+":"+state["binlog_pos"] {
		t.Errorf("gap = %+v, want last read at %v and oldest kept %s:4", gap, state, oldest)
	}

	third := NewMySQLSource(dsn, true)
	third.SetState(state)
	third.SetAcceptedGap(gap.OldestKept)
	t.Cleanup(func() { _ = third.Close() })
	readCtx, readCancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer readCancel()
	rows := readOurRows(readCtx, third, table, 1)
	if len(rows) == 0 {
		t.Fatal("after the gap was accepted the source delivered nothing")
	}
	if id, _ := rows[0]["id"].(float64); int(id) != 3 {
		t.Errorf("after accepting the gap the first row was id=%v, want id=3", rows[0]["id"])
	}
}

// currentBinlog is the newest binlog file, the one being written.
func currentBinlog(t *testing.T, db *sql.DB) string {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), "SHOW BINARY LOGS")
	if err != nil {
		t.Fatalf("show binary logs: %v", err)
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	var name string
	for rows.Next() {
		vals := make([]any, len(cols))
		vals[0] = &name
		for i := 1; i < len(vals); i++ {
			vals[i] = new(sql.RawBytes)
		}
		if err := rows.Scan(vals...); err != nil {
			t.Fatalf("scan: %v", err)
		}
	}
	return name
}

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
	"os"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
	_ "github.com/gsoultan/hermod/pkg/infra/pgdriver"
)

var _ hermod.SlotLagReporter = (*PostgresSource)(nil)

// What the slot lag metric is fed: GetLag measures the slot, SlotLags names
// it, and a measurement that failed leaves no old number behind.
//
//	HERMOD_INTEGRATION=1 POSTGRES_DSN='postgres://…' \
//	go test -tags=integration -run TestSlotLagsNamesTheSlotGetLagMeasured ./pkg/comm/source/postgres/
func TestSlotLagsNamesTheSlotGetLagMeasured(t *testing.T) {
	dsn := os.Getenv("POSTGRES_DSN")
	if os.Getenv("HERMOD_INTEGRATION") != "1" || dsn == "" {
		t.Skip("integration: set HERMOD_INTEGRATION=1 and POSTGRES_DSN to run")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open postgres: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if lvl := scalar(t, db, "SELECT current_setting('wal_level')"); lvl != "logical" {
		t.Skipf("wal_level is %q, CDC needs 'logical'", lvl)
	}
	const slot = "slot_lags_it"
	drop := func() {
		_, _ = db.ExecContext(context.WithoutCancel(t.Context()),
			"SELECT pg_drop_replication_slot(slot_name) FROM pg_replication_slots WHERE slot_name = $1", slot)
	}
	drop()
	t.Cleanup(drop)
	mustExec(t, db, "SELECT pg_create_logical_replication_slot('"+slot+"', 'pgoutput')")
	mustExec(t, db, "CREATE TEMP TABLE slot_lags_fill AS SELECT repeat('x', 500) AS pad FROM generate_series(1, 5000)")

	src := NewPostgresSource(dsn, slot, "slot_lags_pub", []string{"slot_lags_t"}, true, "", time.Second)
	t.Cleanup(func() { _ = src.Close() })
	if got := src.SlotLags(); len(got) != 0 {
		t.Fatalf("before anything was measured: %+v", got)
	}
	lag, err := src.GetLag(t.Context())
	if err != nil || lag == 0 {
		t.Fatalf("GetLag = %d, %v; want the WAL just written", lag, err)
	}
	if got := src.SlotLags(); len(got) != 1 || got[0] != (hermod.SlotLag{Slot: slot, Bytes: lag}) {
		t.Fatalf("SlotLags = %+v, want %s at %d", got, slot, lag)
	}

	drop()
	if _, err := src.GetLag(t.Context()); err == nil {
		t.Fatal("GetLag of a dropped slot succeeded")
	}
	if got := src.SlotLags(); len(got) != 0 {
		t.Fatalf("SlotLags kept %+v after the measurement failed", got)
	}
}

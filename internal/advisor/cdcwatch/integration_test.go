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
	"database/sql"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-mysql-org/go-mysql/mysql"
	"github.com/go-mysql-org/go-mysql/replication"
	_ "github.com/gsoultan/hermod/pkg/infra/mysqldriver"
	_ "github.com/gsoultan/hermod/pkg/infra/pgdriver"
	_ "github.com/sijms/go-ora/v2"
)

// Run with a real server started with wal_level=logical:
//
//	CDCWATCH_PG_DSN='postgres://postgres@127.0.0.1:5432/postgres?sslmode=disable' \
//	go test -tags integration ./internal/advisor/cdcwatch/
func pgDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("CDCWATCH_PG_DSN")
	if dsn == "" {
		t.Skip("CDCWATCH_PG_DSN is not set")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// A slot another program made and left: Hermod finds it on the real
// catalog, measures the WAL it holds and offers the command to drop it,
// without dropping it.
func TestPostgresFindsASlotNobodyReads(t *testing.T) {
	db := pgDB(t)
	ctx := t.Context()
	const name = "cdcwatch_it_debezium"
	_, _ = db.ExecContext(ctx, "SELECT pg_drop_replication_slot($1) FROM pg_replication_slots WHERE slot_name = $1", name)
	if _, err := db.ExecContext(ctx, "SELECT pg_create_logical_replication_slot($1, 'pgoutput')", name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.ExecContext(t.Context(), "SELECT pg_drop_replication_slot($1)", name)
	})
	// Write some WAL behind the slot.
	if _, err := db.ExecContext(ctx, "CREATE TEMP TABLE cdcwatch_fill AS SELECT g, repeat('x', 500) AS pad FROM generate_series(1, 20000) g"); err != nil {
		t.Fatal(err)
	}

	in := Input{Thresholds: Thresholds{StaleAfter: 1, WarnBytes: 1 << 40}}
	r, err := Run(ctx, "pgx", db, in)
	if err != nil {
		t.Fatal(err)
	}
	h := holderNamed(t, r, name)
	if h.Kind != KindLogicalSlot || h.Hermod || h.HeldBytes <= 0 {
		t.Fatalf("holder %+v", h)
	}
	if h.State != StateUnread || !h.Alert || !strings.Contains(h.Fix, name) {
		t.Fatalf("state %s alert %v fix %q", h.State, h.Alert, h.Fix)
	}
	if len(r.Notes) == 0 || !strings.Contains(r.Notes[0], "logical") {
		t.Errorf("notes %v", r.Notes)
	}
	var still int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM pg_replication_slots WHERE slot_name = $1", name).Scan(&still); err != nil || still != 1 {
		t.Fatalf("the check changed the database: %d slots, %v", still, err)
	}
}

func TestPostgresPhysicalSlot(t *testing.T) {
	db := pgDB(t)
	ctx := t.Context()
	const name = "cdcwatch_it_replica"
	_, _ = db.ExecContext(ctx, "SELECT pg_drop_replication_slot($1) FROM pg_replication_slots WHERE slot_name = $1", name)
	if _, err := db.ExecContext(ctx, "SELECT pg_create_physical_replication_slot($1, true)", name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = db.ExecContext(t.Context(), "SELECT pg_drop_replication_slot($1)", name) })
	r, err := Run(ctx, "pgx", db, Input{})
	if err != nil {
		t.Fatal(err)
	}
	if h := holderNamed(t, r, name); h.Kind != KindPhysicalSlot {
		t.Fatalf("kind %s", h.Kind)
	}
}

// Run with a MySQL or MariaDB server with binary logging on, and a second
// login with REPLICATION SLAVE to stand in for another program:
//
//	CDCWATCH_MYSQL_DSN='root@tcp(127.0.0.1:3306)/' \
//	CDCWATCH_MYSQL_READER='maxwell:mx@127.0.0.1:3306' \
//	go test -tags integration ./internal/advisor/cdcwatch/
func TestMySQLFindsAnotherBinlogReader(t *testing.T) {
	dsn, reader := os.Getenv("CDCWATCH_MYSQL_DSN"), os.Getenv("CDCWATCH_MYSQL_READER")
	if dsn == "" || reader == "" {
		t.Skip("CDCWATCH_MYSQL_DSN or CDCWATCH_MYSQL_READER is not set")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	cred, addr, _ := strings.Cut(reader, "@")
	user, pass, _ := strings.Cut(cred, ":")
	host, portText, _ := strings.Cut(addr, ":")
	port, _ := strconv.Atoi(portText)
	syncer := replication.NewBinlogSyncer(replication.BinlogSyncerConfig{
		ServerID: 4242, Flavor: "mariadb", Host: host, Port: uint16(port), User: user, Password: pass,
	})
	t.Cleanup(syncer.Close)
	if _, err := syncer.StartSync(mysql.Position{Name: "", Pos: 4}); err != nil {
		t.Fatal(err)
	}

	var r Report
	deadline := time.Now().Add(5 * time.Second)
	for {
		if r, err = Run(t.Context(), "mysql", db, Input{}); err != nil {
			t.Fatal(err)
		}
		if len(r.Holders) > 1 || time.Now().After(deadline) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	found := false
	for _, h := range r.Holders {
		if h.Kind == KindBinlogReader && h.Client == user {
			found = true
			if h.Hermod || h.State != StateOther {
				t.Errorf("another program's reader: %+v", h)
			}
		}
	}
	if !found {
		t.Fatalf("the %s reader is not reported: %+v", user, r.Holders)
	}
	ret := holderNamed(t, r, "Binlog retention")
	if ret.HeldBytes <= 0 {
		t.Errorf("binlog size not read: %+v", ret)
	}
}

// The watcher's own connection (single, pooler-safe) against a real server.
func TestWatcherScansARealDatabase(t *testing.T) {
	dsn := os.Getenv("CDCWATCH_PG_DSN")
	if dsn == "" {
		t.Skip("CDCWATCH_PG_DSN is not set")
	}
	r, err := checkDatabase(t.Context(), "pgx", dsn, Input{})
	if err != nil {
		t.Fatal(err)
	}
	if r.Engine != EnginePostgres || len(r.Notes) == 0 {
		t.Fatalf("report %+v", r)
	}
}

// Oracle: the user needs the grants in docs/oracle-cdc.md, and
// CDCWATCH_ORACLE_STATE names the state the archive area is in
// (reading, filling, full or off), because only a DBA can bring it there.
func TestOracleArchiveAreaOnARealDatabase(t *testing.T) {
	dsn := os.Getenv("CDCWATCH_ORACLE_DSN")
	if dsn == "" {
		t.Skip("CDCWATCH_ORACLE_DSN not set")
	}
	r, err := checkDatabase(t.Context(), "oracle", dsn, Input{})
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range r.Holders {
		t.Logf("%s %s %s alert=%v held=%s of %s\n  %s\n  fix: %s\n  caution: %s\n  %v", h.Name, h.State, h.Status, h.Alert,
			bytesText(h.HeldBytes), bytesText(h.LimitBytes), h.Reason, h.Fix, h.Caution, h.Facts)
	}
	t.Logf("limited: %q notes: %v", r.Limited, r.Notes)
	want := os.Getenv("CDCWATCH_ORACLE_STATE")
	if want == "" {
		return
	}
	if r.Limited != "" || len(r.Holders) == 0 || string(r.Holders[0].State) != want {
		t.Fatalf("want state %q with nothing hidden, got %+v", want, r)
	}
}

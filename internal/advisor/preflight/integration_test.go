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

package preflight

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/gsoultan/hermod/pkg/infra/mysqldriver"
	_ "github.com/gsoultan/hermod/pkg/infra/pgdriver"
)

func open(t *testing.T, driver, env string) *sql.DB {
	t.Helper()
	dsn := os.Getenv(env)
	if os.Getenv("HERMOD_INTEGRATION") != "1" || dsn == "" {
		t.Skipf("integration: set HERMOD_INTEGRATION=1 and %s to run", env)
	}
	db, err := sql.Open(driver, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// The checks read what they claim to on a real server: a keyless table is
// red, a table with a key and a text column warns of partial updates.
func TestPostgresPreflightReadsARealServer(t *testing.T) {
	db := open(t, "pgx", "POSTGRES_DSN")
	for _, q := range []string{
		"DROP TABLE IF EXISTS preflight_keyless, preflight_notes",
		"CREATE TABLE preflight_keyless (v int)",
		"CREATE TABLE preflight_notes (id int PRIMARY KEY, notes text)",
	} {
		if _, err := db.ExecContext(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(), "DROP TABLE IF EXISTS preflight_keyless, preflight_notes")
	})

	r, err := Run(t.Context(), "pgx", db, Options{Slot: "preflight_none", Tables: []string{"preflight_keyless", "public.preflight_notes", "nope"}})
	if err != nil {
		t.Fatal(err)
	}
	if c := find(t, r, "wal_level is"); c.Status != OK {
		t.Errorf("wal_level = %+v (the test server runs with wal_level=logical)", c)
	}
	if c := find(t, r, "public.preflight_keyless has no primary key"); c.Status != Err {
		t.Errorf("keyless = %+v", c)
	}
	if c := find(t, r, "public.preflight_notes sends partial updates"); c.Status != Warn || c.Detail == "" {
		t.Errorf("notes = %+v", c)
	}
	if c := find(t, r, "public.nope does not exist"); c.Status != Err {
		t.Errorf("missing = %+v", c)
	}
}

func TestMySQLPreflightReadsARealServer(t *testing.T) {
	db := open(t, "mysql", "MYSQL_DSN")
	r, err := Run(t.Context(), "mysql", db, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{"The binary log is on", "binlog_format is ROW", "binlog_row_image is FULL", "Account can read the binary log"} {
		if c := find(t, r, title); c.Status != OK {
			t.Errorf("%s = %+v", title, c)
		}
	}
}

// An account without the replication grants is told the GRANT it needs,
// read from the server's own SHOW GRANTS.
func TestMySQLPreflightNamesTheMissingGrant(t *testing.T) {
	admin := open(t, "mysql", "MYSQL_DSN")
	// The account may read only the DSN's own database. This used to grant on
	// shop.*, the local test database, so in CI, whose DSN names hermod_it,
	// the connection itself was refused before any check ran.
	parsed, err := mysqldriver.ParseConfig(os.Getenv("MYSQL_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	grant := fmt.Sprintf("GRANT SELECT ON `%s`.* TO 'preflight_ro'@", parsed.Database)
	for _, q := range []string{
		// Both hosts: a MariaDB install's anonymous ''@'localhost' would
		// otherwise win over '%' for a connection from the same machine.
		"DROP USER IF EXISTS 'preflight_ro'@'%', 'preflight_ro'@'localhost'",
		"CREATE USER 'preflight_ro'@'%' IDENTIFIED BY 'ro'",
		"CREATE USER 'preflight_ro'@'localhost' IDENTIFIED BY 'ro'",
		grant + "'%'",
		grant + "'localhost'",
	} {
		if _, err := admin.ExecContext(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_, _ = admin.ExecContext(context.Background(), "DROP USER IF EXISTS 'preflight_ro'@'%', 'preflight_ro'@'localhost'")
	})
	cfg := os.Getenv("MYSQL_DSN")
	_, rest, _ := strings.Cut(cfg, "@")
	db, err := sql.Open("mysql", "preflight_ro:ro@"+rest)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	r, err := Run(t.Context(), "mysql", db, Options{})
	if err != nil {
		t.Fatal(err)
	}
	c := find(t, r, "cannot read the binary log")
	if c.Status != Err || !strings.HasPrefix(c.Fix, "GRANT REPLICATION SLAVE, REPLICATION CLIENT ON *.* TO 'preflight_ro'@'") {
		t.Errorf("check = %+v", c)
	}
}

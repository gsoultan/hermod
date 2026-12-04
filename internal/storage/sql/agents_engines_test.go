// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package sql

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gsoultan/hermod/internal/storage"
	_ "github.com/gsoultan/hermod/pkg/infra/pgdriver"
)

// forEachAgentEngine runs an agent test against every engine the metadata
// store supports and this machine can reach: SQLite always, PostgreSQL when
// HERMOD_INTEGRATION=1 and POSTGRES_DSN name a server.
//
// The agents table is read and written through storm's generated code, one
// generated tree per engine, so a test that passes on SQLite says nothing
// about the PostgreSQL tree. Each engine has to be run.
func forEachAgentEngine(t *testing.T, test func(*testing.T, storage.AgentStore, *sqlStorage)) {
	t.Run("sqlite", func(t *testing.T) {
		st, s := agentStore(t)
		test(t, st, s)
	})
	t.Run("postgres", func(t *testing.T) {
		st, s := asAgentStore(t, newPostgresScratchStorage(t, ""))
		test(t, st, s)
	})
}

// newPostgresScratchStorage initialises a SQL store on a database of its own,
// created for this test and dropped after it, so tests neither see each
// other's rows nor depend on what an earlier run left behind. timezone, when
// set, is the database's default TimeZone, which is what decides how a
// timestamp without time zone is read and written.
func newPostgresScratchStorage(t *testing.T, timezone string) *sqlStorage {
	t.Helper()
	dsn := os.Getenv("POSTGRES_DSN")
	if os.Getenv("HERMOD_INTEGRATION") != "1" || dsn == "" {
		t.Skip("integration: set HERMOD_INTEGRATION=1 and POSTGRES_DSN to enable")
	}
	admin, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = admin.Close() })

	name := fmt.Sprintf("hermod_scratch_%d", time.Now().UnixNano())
	if _, err := admin.ExecContext(t.Context(), "CREATE DATABASE "+name); err != nil {
		t.Skipf("integration: cannot create a scratch database: %v", err)
	}
	t.Cleanup(func() {
		_, _ = admin.ExecContext(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
	})
	if timezone != "" {
		if _, err := admin.ExecContext(t.Context(),
			"ALTER DATABASE "+name+" SET timezone TO '"+timezone+"'"); err != nil {
			t.Fatalf("setting the scratch database's timezone: %v", err)
		}
	}

	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatalf("POSTGRES_DSN is not a URL: %v", err)
	}
	u.Path = "/" + name
	scratch := u.String()
	db, err := sql.Open("pgx", scratch)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	s := NewSQLStorage(db, "pgx", WithDSN(scratch)).(*sqlStorage)
	t.Cleanup(func() {
		s.Close()
		_ = db.Close()
	})
	if err := s.Init(t.Context()); err != nil {
		t.Fatalf("Init: %v", err)
	}
	return s
}

// legacyInsertAgent is the statement every release before storm wrote an
// agent with, bound through database/sql exactly as it was.
const legacyInsertAgent = "INSERT INTO agents (id, vhost, name, token_hash, devices, status, created_by, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)"

// An agent saved before Hermod read the agents table through storm has to
// stay readable, with the times it was saved at; and a row storm writes has
// to read back the same through plain SQL, which the rest of Hermod (the
// vhost rename, backups, an operator's psql) still uses.
//
// PostgreSQL is run under a database TimeZone other than UTC on purpose. The
// columns are timestamp WITHOUT time zone, and storm binds a time.Time as a
// timestamptz: if the server converted that to its local wall time, every
// agent would be saved hours off, and a row saved by the old code would read
// back shifted the other way. A UTC server hides both.
func TestAgentsSavedBeforeStormStayReadable(t *testing.T) {
	t.Run("sqlite", func(t *testing.T) { testAgentsSavedBeforeStorm(t, newRotationStorage(t)) })
	t.Run("postgres", func(t *testing.T) {
		testAgentsSavedBeforeStorm(t, newPostgresScratchStorage(t, "Asia/Jakarta"))
	})
}

func testAgentsSavedBeforeStorm(t *testing.T, s *sqlStorage) {
	ctx := t.Context()
	saved := time.Date(2026, 3, 4, 5, 6, 7, 123456000, time.UTC)
	if _, err := s.exec(ctx, legacyInsertAgent, "old", "plant", "line 0", "hash-old",
		`[{"device_id":"tcp:plc","kind":"tcp","tcp":{"address":"10.0.0.5:502"}}]`,
		`{"hostname":"pi"}`, "ada", saved, saved); err != nil {
		t.Fatalf("writing a row the way the old code did: %v", err)
	}

	got, err := s.GetAgent(ctx, "old")
	if err != nil {
		t.Fatalf("GetAgent of a row saved before storm: %v", err)
	}
	if !got.CreatedAt.Equal(saved) || !got.UpdatedAt.Equal(saved) {
		t.Fatalf("times of a row saved before storm = %v / %v, want %v", got.CreatedAt, got.UpdatedAt, saved)
	}
	if got.Name != "line 0" || got.Status.Hostname != "pi" || len(got.Devices) != 1 ||
		got.Devices[0].TCP == nil || got.Devices[0].TCP.Address != "10.0.0.5:502" {
		t.Fatalf("a row saved before storm read back as %+v", got)
	}
	listed, err := s.ListAgents(ctx, "plant")
	if err != nil || len(listed) != 1 || listed[0].ID != "old" {
		t.Fatalf("ListAgents of a row saved before storm = %+v, %v", listed, err)
	}

	// And the other way: a row storm saved, read through database/sql.
	before := time.Now().UTC().Add(-time.Second)
	if err := s.CreateAgent(ctx, sampleAgent("new", "plant", "line 1")); err != nil {
		t.Fatal(err)
	}
	after := time.Now().UTC().Add(time.Second)
	var created time.Time
	if err := s.queryRow(ctx, "SELECT created_at FROM agents WHERE id = ?", "new").Scan(&created); err != nil {
		t.Fatalf("reading a row storm saved through database/sql: %v", err)
	}
	if created.Before(before) || created.After(after) {
		t.Fatalf("storm saved created_at = %v, want between %v and %v: the time was shifted on the way in",
			created, before, after)
	}
	if fresh, err := s.GetAgent(ctx, "new"); err != nil || !fresh.CreatedAt.Equal(created) {
		t.Fatalf("storm read back created_at %v, database/sql read %v (%v)", fresh.CreatedAt, created, err)
	}
}

// A PostgreSQL store is given the connection string as well as the
// database/sql handle, because the tables storm owns are read through a
// caduceus pool storm opens itself; the handle's connections are opened
// without the result formats storm's decoders need. Without one, Init has to
// refuse by name rather than leave every agent call to fail.
func TestPostgresStorageWithoutADSNIsRefused(t *testing.T) {
	db, err := sql.Open("pgx", "postgres://nobody@127.0.0.1:1/none?sslmode=disable&connect_timeout=1")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := NewSQLStorage(db, "pgx").(*sqlStorage)
	err = s.openStorm(t.Context())
	if err == nil || !strings.Contains(err.Error(), "WithDSN") {
		t.Fatalf("openStorm without a DSN: err = %v, want one naming WithDSN", err)
	}
}

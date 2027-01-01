// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package registry

import (
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/infra/dbactivity"
)

// --- DB Lookup timed out with 1000 workflows on one database ---
//
// The pool the registry hands DB Lookup and Execute SQL was capped at 20
// connections, hard-coded, whatever the source said. PR 436 put a Max
// connections field on the source form, which writes pool_max_conns into the
// DSN, but only pgxpool reads that key. This pool parses with pgx.ParseConfig,
// which forwards any key it does not know to the server as a startup
// parameter: PostgreSQL refuses the connection ("unrecognized configuration
// parameter") and so does PgBouncer ("unsupported startup parameter"). So
// raising the limit on the source broke its lookups outright, and leaving it
// alone kept every lookup on the source queued behind 20 connections.

func TestPgPoolConnConfig_TakesThePoolSizeAndDoesNotSendItToTheServer(t *testing.T) {
	cfg, limits, err := pgPoolConnConfig("postgres://u:p@127.0.0.1:5432/db?sslmode=disable&pool_max_conns=120&pool_min_conns=2")
	if err != nil {
		t.Fatal(err)
	}
	if limits.maxConns != 120 {
		t.Errorf("maxConns = %d, want the DSN's 120", limits.maxConns)
	}
	for k := range cfg.RuntimeParams {
		if len(k) >= 5 && k[:5] == "pool_" {
			t.Errorf("startup parameter %q would be sent to the server, which refuses it", k)
		}
	}
}

func TestPgPoolConnConfig_DefaultsThePoolSize(t *testing.T) {
	_, limits, err := pgPoolConnConfig("postgres://u:p@127.0.0.1:5432/db?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	if limits.maxConns != defaultSQLPoolMaxConns {
		t.Errorf("maxConns = %d with none in the DSN, want %d", limits.maxConns, defaultSQLPoolMaxConns)
	}
}

func TestPgPoolConnConfig_RejectsANonPositivePoolSize(t *testing.T) {
	for _, v := range []string{"0", "-3", "many"} {
		if _, _, err := pgPoolConnConfig("postgres://u:p@127.0.0.1:5432/db?pool_max_conns=" + v); err == nil {
			t.Errorf("pool_max_conns=%s accepted; a typo must not silently become a different limit", v)
		}
	}
}

func TestSizeSQLPool_AppliesTheLimit(t *testing.T) {
	db, err := openSQLDB("pgx", "postgres://u:p@127.0.0.1:1/db?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	sizeSQLPool(db, poolLimits{maxConns: 120})
	if got := db.Stats().MaxOpenConnections; got != 120 {
		t.Errorf("MaxOpenConnections = %d, want 120", got)
	}
}

// --- Every lookup pinged before it queried ---
//
// GetOrOpenDB pinged the cached pool on every call, and DB Lookup calls it for
// every message. Each lookup therefore took a connection twice and made two
// round trips -- through PgBouncer in transaction mode, two server
// assignments -- halving what the pool and the pooler could serve. When the
// pool was saturated the ping itself queued for a connection for up to 5s
// before the query even started. A pool that answered a moment ago is not
// asked again until poolCheckInterval has passed.

func TestCachedPool_DoesNotPingAPoolThatWasJustChecked(t *testing.T) {
	connStr := "postgres://u:p@" + silentServer(t) + "/db?sslmode=disable"
	src := storage.Source{ID: "pg", Type: "postgres", Config: map[string]string{"connection_string": connStr}}
	r := NewRegistry(&mockStorage{})
	db, err := openSQLDB("pgx", connStr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	entry := newPooledDB(src.ID, db)
	r.dbPoolMu.Lock()
	r.dbPool[dbPoolKey(src)] = entry
	r.dbPoolMu.Unlock()

	// A ping on this pool would hang on the silent server until the caller's
	// deadline; one that is skipped returns at once.
	start := time.Now()
	got, err := r.GetOrOpenDB(src)
	if err != nil {
		t.Fatal(err)
	}
	if got != db {
		t.Fatal("a different pool was returned")
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("GetOrOpenDB took %s: it pinged a pool that was checked a moment ago", d)
	}
}

func TestPooledDB_PingsAgainOnceTheCheckIsOld(t *testing.T) {
	old := poolCheckInterval
	poolCheckInterval = time.Millisecond
	t.Cleanup(func() { poolCheckInterval = old })

	e := newPooledDB("pg", &sql.DB{})
	time.Sleep(5 * time.Millisecond)
	if e.recentlyChecked() {
		t.Error("a check older than poolCheckInterval still counted as recent")
	}
	e.markChecked()
	poolCheckInterval = time.Hour
	if !e.recentlyChecked() {
		t.Error("a check just made did not count as recent")
	}
	// An entry built without the clock (tests, older code) always pings.
	if (pooledDB{}).recentlyChecked() {
		t.Error("an entry with no check clock skipped its ping")
	}
}

// The lookup pool names itself apart from the sources' and sinks' pool, so a
// DBA reading pg_stat_activity can tell a waiting lookup from a poll.
func TestPgPoolConnConfig_NamesTheLookupPool(t *testing.T) {
	t.Setenv("PGAPPNAME", "")
	cfg, _, err := pgPoolConnConfig("postgres://u:p@127.0.0.1:5432/db?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.RuntimeParams["application_name"]; got != sqlStepsApplicationName {
		t.Errorf("application_name = %q, want %q", got, sqlStepsApplicationName)
	}
	cfg, _, err = pgPoolConnConfig("postgres://u:p@127.0.0.1:5432/db?sslmode=disable&application_name=mine")
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.RuntimeParams["application_name"]; got != "mine" {
		t.Errorf("application_name = %q, want the DSN's own", got)
	}
}

// v1.27.1: with Max connections left blank the pool is still 20, but the bulk
// gate was given no ceiling at all, so SQL steps could take every connection
// the pool had and lookups were left to the tuner alone. The ceiling now comes
// from the pool's real size: 15 of 20, a quarter kept for lookups.
func TestBindSQLPool_ABlankMaxConnectionsStillBoundsBulkQueries(t *testing.T) {
	connStr := "postgres://u@127.0.0.1:1/" + strings.ReplaceAll(t.Name(), "/", "_") + "?sslmode=disable"
	db, err := sql.Open("pgx", connStr)
	if err != nil {
		t.Fatal(err)
	}
	sizeSQLPool(db, defaultPoolLimits())
	bindSQLPool(db, "pgx", connStr)
	t.Cleanup(func() { closeSQLPool(db) })

	d := dbactivity.OfPool(db)
	if d == nil {
		t.Fatal("the pool is not tracked")
	}
	if got := d.Limit(); got != 15 {
		t.Errorf("bulk limit = %d with Max connections blank (pool of 20), want 15", got)
	}
}

// --- "connection reset by peer" on a lookup behind PgBouncer ---
//
// The pool kept an unused connection for 60 seconds and one in use for good,
// whatever the source said, so anything in between with a shorter idle limit
// (PgBouncer's client_idle_timeout, a firewall) had dropped it by the time the
// next lookup used it. The limits are now shorter, and the connection string
// sets them under the names the sources' and sinks' pool already reads.

func TestPgPoolConnConfig_TakesHowLongConnectionsAreKept(t *testing.T) {
	const dsn = "postgres://u:p@127.0.0.1:5432/db?sslmode=disable"
	for _, c := range []struct {
		params         string
		idle, lifetime time.Duration
	}{
		{"", sqlPoolIdleTime, sqlPoolLifetime},
		{"&pool_max_conn_idle_time=5s", 5 * time.Second, sqlPoolLifetime},
		{"&pool_max_conn_lifetime=10m", sqlPoolIdleTime, 10 * time.Minute},
	} {
		cfg, limits, err := pgPoolConnConfig(dsn + c.params)
		if err != nil {
			t.Fatalf("%q: %v", c.params, err)
		}
		if limits.idleTime != c.idle || limits.lifetime != c.lifetime {
			t.Errorf("%q: idle %s, lifetime %s; want %s, %s", c.params, limits.idleTime, limits.lifetime, c.idle, c.lifetime)
		}
		for k := range cfg.RuntimeParams {
			if strings.HasPrefix(k, "pool_") {
				t.Errorf("startup parameter %q would be sent to the server, which refuses it", k)
			}
		}
	}
	for _, bad := range []string{"&pool_max_conn_idle_time=soon", "&pool_max_conn_lifetime=0s"} {
		if _, _, err := pgPoolConnConfig(dsn + bad); err == nil {
			t.Errorf("%s accepted; a typo must not silently become the default", bad)
		}
	}
}

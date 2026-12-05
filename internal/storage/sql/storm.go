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
	"errors"
	"sync"
	"time"

	"github.com/gsoultan/hermod/pkg/infra/pgxutil"
	"github.com/gsoultan/storm/v2/runtime/caduceusdrv"
	"github.com/gsoultan/storm/v2/runtime/sqlitedrv"
)

// Some platform tables are read and written through code storm generated
// from internal/storage/sql/stormmodel rather than through hand-written SQL.
// storm fixes the SQL dialect when the code is generated, and Hermod picks
// its database when it starts, so there is one generated tree per engine
// (stormgen/pg, stormgen/lite) and the store chooses one here, once, by its
// driver. Hermod still creates and migrates those tables itself; storm only
// reads and writes rows. See scripts/stormgen.sh.

// Option configures a SQL store.
type Option func(*sqlStorage)

// WithDSN gives the store the connection string its handle was opened with.
//
// A PostgreSQL store needs it. storm's generated decoders read PostgreSQL's
// binary result format, which a connection has to be asked for when it is
// opened, and the database/sql handle's connections were opened without
// that, so the store opens a small caduceus pool of its own from the DSN.
// SQLite needs nothing: storm reads it through the same *sql.DB.
func WithDSN(dsn string) Option { return func(s *sqlStorage) { s.dsn = dsn } }

// stormPoolConns is the most connections the store's own PostgreSQL pool
// holds. Only the tables storm owns go through it, each call a single
// statement, so it is small next to the database/sql handle's twenty.
const stormPoolConns = 4

// errStormNeedsDSN is a PostgreSQL store built without WithDSN.
var errStormNeedsDSN = errors.New("the PostgreSQL metadata store reads the agents table through " +
	"storm, which opens its own connection pool from the connection string: build the store " +
	"with sql.WithDSN(connectionString)")

// stormTables is what storm serves for this store's engine.
type stormTables struct {
	agents agentTable

	// pool is the PostgreSQL pool storm's tables use; nil on SQLite, where
	// they share the store's *sql.DB.
	pool *caduceusdrv.Pool
}

// stormState guards opening stormTables once.
type stormState struct {
	mu     sync.Mutex
	tables *stormTables
}

// openStorm opens what storm's generated code runs on, once. It is called
// from Init so a bad connection string stops start-up, and again on first
// use by anything that runs before Init. A failure is not remembered: the
// next call tries again, as Init's retry loop expects.
func (s *sqlStorage) openStorm(ctx context.Context) error {
	_, err := s.stormTables(ctx)
	return err
}

func (s *sqlStorage) stormTables(ctx context.Context) (*stormTables, error) {
	s.storm.mu.Lock()
	defer s.storm.mu.Unlock()
	if s.storm.tables != nil {
		return s.storm.tables, nil
	}
	t, err := s.newStormTables(ctx)
	if err != nil {
		return nil, err
	}
	s.storm.tables = t
	return t, nil
}

func (s *sqlStorage) newStormTables(ctx context.Context) (*stormTables, error) {
	switch s.driver {
	case "sqlite":
		return &stormTables{agents: liteAgents{ex: sqlitedrv.NewPool(s.db)}}, nil
	case "pgx", "postgres":
		pool, err := openStormPostgres(ctx, s.dsn)
		if err != nil {
			return nil, err
		}
		return &stormTables{agents: pgAgents{ex: pool}, pool: pool}, nil
	}
	// MySQL and SQL Server have no generated tree: the hand-written tables
	// do not initialise on either today (a TEXT primary key), so there is
	// no saved data to keep reading. Their agent calls say so.
	return &stormTables{}, nil
}

// openStormPostgres opens the store's own caduceus pool, parsing the DSN the
// way every other PostgreSQL pool in Hermod does: its own keys stripped, the
// connection named, and no statement kept on the server behind a declared
// transaction pooler.
func openStormPostgres(ctx context.Context, dsn string) (*caduceusdrv.Pool, error) {
	if dsn == "" {
		return nil, errStormNeedsDSN
	}
	conn, pooled, err := pgxutil.ParseWireConfig(pgxutil.NormalizeSSLMode(dsn), pgxutil.ApplicationName)
	if err != nil {
		return nil, err
	}
	cfg := caduceusdrv.PoolConfig{Conn: conn, MaxConns: stormPoolConns, MaxConnIdleTime: time.Minute}
	if pooled {
		cfg.StatementCacheCapacity = -1
	}
	return caduceusdrv.NewPoolConfig(ctx, cfg)
}

// Close releases the pool the store opened for storm, if it opened one. The
// *sql.DB the store was given is the caller's, and is left open.
func (s *sqlStorage) Close() {
	s.storm.mu.Lock()
	defer s.storm.mu.Unlock()
	if s.storm.tables != nil && s.storm.tables.pool != nil {
		s.storm.tables.pool.Close()
	}
	s.storm.tables = nil
}

// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

// Package pgxutil centralizes pgx connection configuration so that every
// Postgres connection (source metadata, sink pool, pgvector pool, state store)
// is built consistently and is safe to use behind a transaction/statement
// pooling proxy such as PgBouncer.
//
// PgBouncer in transaction or statement pooling mode multiplexes client
// sessions onto a small set of backend connections. Server-side prepared
// statements and the extended query protocol (pgx's default) break in that
// environment with errors like
//
//	ERROR: prepared statement "stmtcache_xxx" already exists
//
// because a cached statement created on one backend may be executed on a
// different one. To avoid this we switch pgx to the simple/exec query mode and
// disable the statement and description caches whenever the connection targets
// a pooler.
package pgxutil

import (
	"context"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gsoultan/caduceus"
	"github.com/gsoultan/hermod/pkg/infra/sharedcall"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// poolerParams are custom, non-libpq query parameters callers may add to a
// connection string to declare that it points at a pooler. They are stripped
// before the string is handed to pgx (which would otherwise forward unknown
// keys as Postgres startup parameters and fail the handshake).
const (
	paramPgBouncer = "pgbouncer"
	paramPoolMode  = "pool_mode"
)

// IsPooledConnString reports whether connString declares that it targets a
// transaction/statement pooling proxy (e.g. PgBouncer) via the custom
// "pgbouncer=true" or "pool_mode=transaction|statement" markers.
func IsPooledConnString(connString string) bool {
	_, pooled := stripPoolerParams(connString)
	return pooled
}

// ApplyPoolerSafety configures a pgx connection config for use behind a
// transaction/statement pooling proxy by disabling the extended protocol's
// server-side prepared-statement and description caches.
func ApplyPoolerSafety(cfg *pgx.ConnConfig) {
	if cfg == nil {
		return
	}
	cfg.DefaultQueryExecMode = pgx.QueryExecModeExec
	cfg.StatementCacheCapacity = 0
	cfg.DescriptionCacheCapacity = 0
}

// ParseConfig parses connString into a pgx connection config, transparently
// stripping the custom pooler markers and applying pooler-safe settings when
// they are present. The second return value reports whether the connection was
// detected to target a pooler.
func ParseConfig(connString string) (*pgx.ConnConfig, bool, error) {
	return ParseConfigAs(connString, ApplicationName)
}

// ParseConfigAs is ParseConfig for connections that name themselves appName
// unless the DSN or PGAPPNAME already gives one.
func ParseConfigAs(connString, appName string) (*pgx.ConnConfig, bool, error) {
	cleaned, pooled := stripPoolerParams(connString)
	cfg, err := pgx.ParseConfig(cleaned)
	if err != nil {
		return nil, pooled, err
	}
	if pooled {
		ApplyPoolerSafety(cfg)
	}
	nameConnection(cfg, appName)
	return cfg, pooled, nil
}

// ApplicationName is the application_name Hermod's PostgreSQL connections
// report when the connection string does not set one.
//
// They used to report none. On a database saturated by long reports a DBA
// read pg_stat_activity and could not tell which sessions were Hermod's, or
// whether its lookups were running at all. PgBouncer passes the name through
// to the server connection it assigns.
const ApplicationName = "hermod"

// nameConnection sets application_name unless the DSN or PGAPPNAME did:
// pgx has already read both into RuntimeParams.
func nameConnection(cfg *pgx.ConnConfig, appName string) {
	if cfg.RuntimeParams == nil {
		cfg.RuntimeParams = map[string]string{}
	}
	if cfg.RuntimeParams["application_name"] == "" {
		cfg.RuntimeParams["application_name"] = appName
	}
}

// ParsePoolConfig parses connString into the config of a caduceus pool,
// applying the pooler-safe settings when a pooler is declared: no prepared
// statement is kept on the server, so nothing outlives the Sync that a
// transaction pooler may hand to another server connection.
//
// The pool_* settings pgxpool read (pool_max_conns, pool_min_conns and the
// durations) are read the same way, so a connection string written for pgx
// sizes the pool it always did.
func ParsePoolConfig(connString string) (*caduceus.PoolConfig, bool, error) {
	cleaned, pooled := stripPoolerParams(connString)
	cfg, err := caduceus.ParsePoolConfig(cleaned)
	if err != nil {
		return nil, pooled, err
	}
	if pooled {
		applyPoolSafety(cfg)
	}
	nameWireConnection(cfg.ConnConfig, ApplicationName)

	// Raise the pool size, but only when nobody asked for a particular one.
	//
	// This used to be `if cfg.MaxConns <= 10 { cfg.MaxConns = 50 }`, which
	// cannot tell a small default from a deliberate cap: an operator who
	// set pool_max_conns=5 got 50 instead, per DSN. Managed Postgres sells
	// connection limits, PgBouncer pools are sized on purpose, and the stock
	// max_connections is 100 — three DSNs at the inflated size exhaust it, and
	// the server then drops connections mid-query somewhere unrelated.
	if !hasExplicitPoolSize(cleaned) {
		cfg.MaxConns = defaultMaxConns
	}
	cfg.HealthCheckPeriod = 1 * time.Minute

	return cfg, pooled, nil
}

// applyPoolSafety is ApplyPoolerSafety for a caduceus pool: with the
// statement cache off, a statement is parsed into the unnamed statement in the
// same Sync as its Bind, so no server-side statement outlives the Sync.
func applyPoolSafety(cfg *caduceus.PoolConfig) {
	cfg.Options.StatementCacheCapacity = -1
}

// ParsePgxPoolConfig is ParsePoolConfig for the pgxpool that the pgvector
// sink and retriever still open.
func ParsePgxPoolConfig(connString string) (*pgxpool.Config, bool, error) {
	cleaned, pooled := stripPoolerParams(connString)
	cfg, err := pgxpool.ParseConfig(cleaned)
	if err != nil {
		return nil, pooled, err
	}
	if pooled {
		ApplyPoolerSafety(cfg.ConnConfig)
	}
	nameConnection(cfg.ConnConfig, ApplicationName)
	if !hasExplicitPoolSize(cleaned) {
		cfg.MaxConns = defaultMaxConns
	}
	cfg.HealthCheckPeriod = 1 * time.Minute
	return cfg, pooled, nil
}

// defaultMaxConns is what Hermod uses when a DSN says nothing. pgx defaults to
// roughly the CPU count, which is too few for the number of concurrent
// workflows a single engine drives.
const defaultMaxConns int32 = 50

// hasExplicitPoolSize reports whether the DSN sets pool_max_conns itself, in
// either the URL or the keyword/value form.
func hasExplicitPoolSize(connString string) bool {
	if strings.Contains(connString, "://") {
		if u, err := url.Parse(connString); err == nil {
			return u.Query().Has("pool_max_conns")
		}
		// Unparseable: fall through to the substring check rather than
		// silently overriding a setting that may well be there.
	}
	for field := range strings.FieldsSeq(connString) {
		if strings.HasPrefix(field, "pool_max_conns=") {
			return true
		}
	}
	return strings.Contains(connString, "pool_max_conns=")
}

// stripPoolerParams removes the custom pooler markers from connString (in both
// URL and keyword/value DSN forms) and reports whether any of them declared a
// pooled connection.
func stripPoolerParams(connString string) (string, bool) {
	if connString == "" {
		return connString, false
	}
	if strings.Contains(connString, "://") {
		return stripURLPoolerParams(connString)
	}
	return stripDSNPoolerParams(connString)
}

func stripURLPoolerParams(connString string) (string, bool) {
	u, err := url.Parse(connString)
	if err != nil {
		return connString, false
	}
	q := u.Query()
	pooled := truthyPgBouncer(q.Get(paramPgBouncer)) || poolingMode(q.Get(paramPoolMode))
	q.Del(paramPgBouncer)
	q.Del(paramPoolMode)
	q.Del(ParamLookupReserve)
	u.RawQuery = q.Encode()
	return u.String(), pooled
}

func stripDSNPoolerParams(connString string) (string, bool) {
	fields := strings.Fields(connString)
	kept := make([]string, 0, len(fields))
	pooled := false
	for _, f := range fields {
		key, val, found := strings.Cut(f, "=")
		if !found {
			kept = append(kept, f)
			continue
		}
		switch strings.ToLower(key) {
		case paramPgBouncer:
			if truthyPgBouncer(strings.Trim(val, "'\"")) {
				pooled = true
			}
		case paramPoolMode:
			if poolingMode(strings.Trim(val, "'\"")) {
				pooled = true
			}
		case ParamLookupReserve:
		default:
			kept = append(kept, f)
		}
	}
	return strings.Join(kept, " "), pooled
}

func truthyPgBouncer(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "true", "1", "yes", "on":
		return true
	default:
		return false
	}
}

func poolingMode(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "transaction", "statement":
		return true
	default:
		return false
	}
}

// DefaultPooler is the global connection pooler used by sources and sinks to
// share backend connections.
var DefaultPooler = NewPooler()

// Pooler caches and reuses caduceus.Pool instances based on connection strings.
// It ensures that multiple workflow nodes targeting the same database share the
// same underlying connection pool, reducing the load on the database or proxy.
type Pooler struct {
	pools sync.Map // map[string]*caduceus.Pool
	// pooled records, per cache key, whether the pool goes through a
	// transaction/statement pooler, declared or detected.
	pooled sync.Map // map[string]bool
	calls  sharedcall.Group
}

// NewPooler creates a new connection pooler.
func NewPooler() *Pooler {
	return &Pooler{}
}

// Get returns a shared pool for the given connection string. If no pool exists
// for the string, a new one is created and cached.
func (p *Pooler) Get(ctx context.Context, connString string) (*caduceus.Pool, error) {
	cleaned, declaredPooled, err := ParsePoolConfig(connString)
	if err != nil {
		return nil, err
	}

	// Use the cleaned DSN (without our custom pgbouncer=true markers) as the cache key.
	key, _ := stripPoolerParams(connString)

	if val, ok := p.pools.Load(key); ok {
		pool, _ := val.(*caduceus.Pool)
		return pool, nil
	}

	// One goroutine creates the pool for this key and every concurrent caller
	// shares its result. The creation runs on a context that outlives any one
	// caller's cancellation (see package sharedcall): a source stopping while a
	// sink waited on the same pool used to fail the sink with that source's
	// "context canceled".
	val, err := p.calls.Do(ctx, key, func(ctx context.Context) (any, error) {
		// Double check if pool was created while waiting.
		if v, ok := p.pools.Load(key); ok {
			return v, nil
		}

		// Create a new pool.
		pool, err := caduceus.NewPoolConfig(ctx, cleaned)
		if err != nil {
			return nil, err
		}

		// Verify the connection before caching it.
		if err := pool.Ping(ctx); err != nil {
			pool.Close()
			return nil, err
		}

		pooled := declaredPooled
		if !DeclaresPooler(connString) {
			pool, pooled, err = p.detectProxy(ctx, pool, cleaned)
			if err != nil {
				return nil, err
			}
		}

		p.pooled.Store(key, pooled)
		p.pools.Store(key, pool)
		return pool, nil
	})

	if err != nil {
		return nil, err
	}
	pool, _ := val.(*caduceus.Pool)
	return pool, nil
}

// detectProxy finds a pooler the connection string did not declare, and if
// there is one, replaces pool with one in the pooler-safe query mode. A probe
// that fails leaves the pool as it is: it is the pool that worked.
func (p *Pooler) detectProxy(ctx context.Context, pool *caduceus.Pool, cfg *caduceus.PoolConfig) (*caduceus.Pool, bool, error) {
	proxied, err := probeProxy(ctx, pool)
	if err != nil || !proxied {
		return pool, false, nil //nolint:nilerr // a probe that fails keeps the pool that worked
	}
	pool.Close()
	safe := cfg.Copy()
	applyPoolSafety(safe)
	pool, err = caduceus.NewPoolConfig(ctx, safe)
	if err != nil {
		return nil, true, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, true, err
	}
	return pool, true, nil
}

// Pooled reports whether the shared pool for connString goes through a
// transaction/statement pooler, whether the connection string said so or
// Get found it. Before Get has opened that pool, it reports what the
// connection string declares.
func (p *Pooler) Pooled(connString string) bool {
	key, declared := stripPoolerParams(connString)
	if v, ok := p.pooled.Load(key); ok {
		pooled, _ := v.(bool)
		return pooled
	}
	return declared
}

// Close closes all cached pools and clears the cache.
func (p *Pooler) Close() {
	p.pools.Range(func(key, value any) bool {
		if pool, ok := value.(*caduceus.Pool); ok {
			pool.Close()
		}
		p.pools.Delete(key)
		p.pooled.Delete(key)
		return true
	})
}

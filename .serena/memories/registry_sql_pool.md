# The registry's database/sql pool (DB Lookup, Execute SQL)

Two pool families talk to one PostgreSQL source. Do not confuse them:

| Pool | Who | Where | Size |
| :--- | :--- | :--- | :--- |
| pgxutil `DefaultPooler` (pgxpool) | Postgres sources and sinks | `pkg/infra/pgxutil` | 50, or `pool_max_conns` |
| registry `dbPool` (`*sql.DB`, pgx stdlib) | `db_lookup`, `execute_sql`, scd, discovery — anything via `GetOrOpenDB` | `internal/engine/registry/sql_pool.go` | 20 (`defaultSQLPoolMaxConns`), or `pool_max_conns` |

Both are per source per worker process. A fix to one does not reach the other: PR 436's
PgBouncer detection and Max connections field reached only the pgxpool until the follow-up.

- **`pool_max_conns` must be stripped from `RuntimeParams`.** Only `pgxpool.ParseConfig`
  removes `pool_*` keys; `pgx.ParseConfig` forwards unknown keys as startup parameters, and
  PostgreSQL ("unrecognized configuration parameter") and PgBouncer ("unsupported startup
  parameter", 08P01) refuse the connection. `pgPoolConnConfig` reads it and deletes every
  `pool_*` key. Any new code that parses a DSN with `pgx.ParseConfig` needs the same.
- **Proxy detection:** `openPostgresPool` probes one connection (`pgxutil.ProbeConn` via
  `sql.Conn.Raw`) unless `pgxutil.DeclaresPooler`, and reopens with `ApplyPoolerSafety` when
  the server's port differs from the dialled one. Without it, transaction-mode PgBouncer with
  `max_prepared_statements = 0` fails with `42P05 prepared statement ... already exists`.
- **No ping per call.** `cachedPool` pings at most every `poolCheckInterval` (30s) per pool;
  `pooledDB.checked` records the last good-or-busy ping. A ping per lookup doubled connection
  acquisitions and PgBouncer server assignments, and queued behind a saturated pool for up to
  `poolPingTimeout`. Entries built without `newPooledDB` (tests) always ping.
- **application_name:** `pgxutil.ParseConfig`/`ParsePoolConfig` default it to `hermod`
  (`pgxutil.ApplicationName`); this pool uses `ParseConfigAs(..., "hermod-sql-steps")`. A DSN
  value or `PGAPPNAME` wins (pgx reads both into `RuntimeParams` first). Added after a
  saturated customer database showed every session unnamed and nobody could say which were
  Hermod's. PgBouncer passes it through to the server connection.
- Tests: `sql_pool_size_test.go`; `sql_pool_pgbouncer_integration_test.go`
  (`-tags integration`, `PGBOUNCER_DSN` in transaction mode with no marker; set
  `pgbouncer=false` in it to watch the 42P05 failure come back).

## Dropped connections ("connection reset by peer", Dec 2026)

- The driver's `ResetSession` (`CheckConn`) only sees a close that has *arrived*. A firewall/NAT
  drop answers the next query with a RST, so the query is what finds out, and its neighbours in
  the pool are dead too: a plain retry on the pool gets another dead one.
- Limits: `poolLimits` in `sql_pool.go`, idle 30s (`pool_max_conn_idle_time`), lifetime 30m
  (`pool_max_conn_lifetime`). Same keys caduceus's `ParsePoolConfig` reads for the shared pool;
  source form fields write them; `BuildConnectionString` drops a value that is not a duration.
- `sqlutil.ConnectionLost(err)` classifies by type/SQLSTATE (never dial errors, timeouts, 08P01);
  `sqlutil.LiveConn(ctx, db)` pings connections until one answers, closing the dead.
- DB Lookup (`lookup/conn_lost.go`, `poolUse.queryRows`): retries once on a LiveConn unless
  `sqlutil.StatementMayWrite`, or in a preview (its transaction died with the connection).
  Failure is `hermod.Diagnosed` kind `connection_lost`. Execute SQL does not retry: it writes.
- Prepared statements needed no change: off already behind a detected or declared pooler.
- Tests: `db_lookup_reset_test.go`, `connlost_test.go`, registry
  `lookup_dropped_connection_integration_test.go` (`PGBOUNCER_DSN`; a proxy that resets).

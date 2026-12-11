### Moving Hermod's PostgreSQL access from pgx/pglogrepl to caduceus

Goal (owner's request): caduceus (`github.com/gsoultan/caduceus`, the owner's pure-Go driver)
replaces pgx and pglogrepl completely, without breaking anything. Done one area at a time, each
proven against real PostgreSQL before the next.

**Step 1 — replication stream (done).** `pkg/comm/source/postgres` no longer imports pglogrepl;
go.mod no longer requires it.

- The replication connection (`replConn`, `snapshotHoldConn`, the probe) is a `*wire.Conn`,
  dialled by `dialReplication` from `pgxutil.ParseWireConfig` (strips `pgbouncer`, `pool_mode`,
  `pool_lookup_reserve`; caduceus itself drops pgx-only keys such as `pool_max_conns`).
- Slot creation: `replication.CreateReplicationSlot` with `Snapshot: "export"` sends no snapshot
  keyword, which every server from 10 on reads as export. The old two-spelling retry and
  `isSyntaxError` are gone.
- **`receiveStream` (stream_receive.go) is load-bearing.** It bounds `wire.Conn.Receive` with a
  read deadline plus `context.AfterFunc`, and never uses `wire.Conn.Watch`: a guard *closes* the
  connection when its context ends, and a stopping stream must still read to the open
  transaction's Commit (`receiveOpenCommit`) and send the final standby update
  (`confirmFinalPosition`). A timeout leaves the bytes buffered; the next Receive returns the
  same message whole.
- A received body aliases the connection's read buffer until the next Receive. Text columns are
  copied by `string()`; binary ones by `bytes.Clone` in `decodeTupleColumn`.
- `replication.ParseXLogData` / `ParseKeepalive` take the CopyData body *including* its first
  byte (pglogrepl took it without). `WALRecord.End()` is the position just past the record.
- LSN text is identical (`%X/%X`, upper case, unpadded), so stored `lsn`/`commit_lsn` metadata
  and hub replay positions are unchanged.
- `pgxutil.SQLState(err)` classifies by SQLSTATE through the `SQLState()` method both
  `*wire.Error` and `*pgconn.PgError` have, so checks work during the coexistence.

**Step 2 — shared pool, postgres source read paths, postgres sink (done).**

- `pgxutil.DefaultPooler` / `Pooler.Get` return `*caduceus.Pool`. `pgxutil.ParsePoolConfig`
  returns `*caduceus.PoolConfig` (reads `pool_max_conns` and the other `pool_*` keys as pgxpool
  did; default 50 conns, 1m health check). Pooler safety on caduceus is
  `Options.StatementCacheCapacity = -1` (statement parsed into the unnamed statement in the
  same Sync as its Bind). (`ParsePgxPoolConfig` was removed in step 3.)
- Proxy detection runs `SELECT current_setting('port')` over the *simple* protocol at wire level
  (`conn.Wire().Exec`). caduceus has simple protocol on `wire.Conn` (`Exec`, `QueryText`); the
  root `Conn.Exec` also uses it when there are no arguments.
- **Value shapes: `sqlutil.DecodePGRow(rows.Fields(), rows.RawValues())`**, not `rows.Values()`.
  `DecodePGColumn` keeps what messages carried on pgx: numeric as `json.Number` (NaN/Infinity as
  the server's text), interval as the server's text from the binary parts (never a
  `time.Duration`, which loses days), inet with its prefix length (`/32`, `/128`), and arrays of
  numeric/inet/cidr/interval/macaddr element by element via `codec.SplitArray`
  (caduceus PR #12). **Multidimensional arrays are flattened** (`{{1,2},{3,4}}` -> `[1,2,3,4]`),
  as pgx did on both read paths; #471 briefly nested them on the native path, step 3 restored
  the flat shape so both paths agree. Deliberate changes, all from pgx shapes no workflow could use: infinite
  date/timestamp is `"infinity"` (pgx: `1`), numeric Infinity survives (pgx: `0`), bit, ranges
  and tsvector are text (pgx: structs), `"char"` is text (pgx: int32), time[]/interval[]/macaddr[]
  elements are text (pgx: structs/base64). The snapshot and sink Browse paths now apply the same
  rule as poll/Sample/ExecuteSQL (they used to only turn `[]byte` into a string).
- Snapshot connection is a `*caduceus.Conn` (`openMetadataConn`), cursor in a `*caduceus.Tx`
  with `caduceus.RepeatableRead` when bound to the slot's exported snapshot.
- Sink: `pgExecutor` is over `*caduceus.Pool`/`*caduceus.Tx`; COPY via
  `tx.CopyFrom(ctx, []string{staging}, cols, caduceus.CopyFromRows(rows))`; SQLSTATE checks via
  `pgxutil.SQLState`. Errors from caduceus are `*wire.Error` (`Code`, `SQLState()`), wrapped in
  `*wire.ConnectError` at connect time (it unwraps).

**Step 3 — everything else (done). go.mod no longer requires pgx or pglogrepl.**

- **Driver names unchanged.** `pkg/infra/pgdriver` registers caduceus's `stdlib.Driver` under
  `"pgx"` and `"postgres"` (blank-import it). Every `sql.Open("pgx", ...)`, every stored driver
  name and every `sqlutil.CanonicalDriver` rule keeps working.
- Registry `database/sql` pools: `stdlib.OpenDB(*wire.Config, pgxutil.ConnOptions(pooled))`;
  `pgxutil.ParseConfig` returns `(*wire.Config, pooled, error)`; `pool_max_conns` read with
  `wire.Settings` (ParseConfig drops it). `ConnOptions(true)` = statement cache off (pooler-safe).
  `ProbeWire` replaces `ProbeConn`.
- `sqlutil` has no pgtype: `DecodeColumn`'s array path (`pgarray.go`) maps the driver's type
  name (`_INT4`, `_INET`, ...) to an element OID and reuses `decodePGArray`. caduceus stdlib
  needed type names for inet/cidr/macaddr/macaddr8/timetz and their arrays (PR #12).
- **caduceus bug found here, fixed in PR #12:** `codec.Encode` did not call a `driver.Valuer`
  (`Value() (driver.Value, error)` is not `codec.Valuer`), and the stdlib driver's
  `CheckNamedValue` passes everything through, so `sql.NullString{}` reached the server as JSON
  text. Caught by `internal/storage/sql` `TestCreateLogsWritesThroughOnPostgres`.
- Advisors (queryplan, dbdiag pooler, preflight, cdcwatch), txsql (2PC), pgvector sink, genai
  retriever, yugabyte source, scripts and all tests are on caduceus; SQLSTATE via `*wire.Error`.

Verified on PostgreSQL 16: `HERMOD_INTEGRATION=1 POSTGRES_DSN=... go test -race
-tags=integration` for `pkg/comm/source/postgres` (needs `max_prepared_transactions>0` for the
sink's 2PC tests, `max_slot_wal_keep_size=1MB -c max_wal_size=32MB` for the lost-slot test) and
`pkg/comm/sink/postgres`; registry `TestE2E*` need a server on localhost:5432 with databases
`hermod_metadata`, `hermod_test_source`, `hermod_test_sink`.

**caduceus v0.2.1 (pinned after step 3).** `replication.WALRecord.End()` is gone: Start plus the
decoded message's length was never a WAL position (pglogrepl examples used the same sum). A
large value moved it past unsent transactions, and confirming it let the server skip them. The
source now uses `xld.Start` as a change's position and `CommitMessage.TransactionEndLSN` when
finishing an open transaction (`received_position_test.go`). Message `lsn` metadata is the
record's start now, a little lower than before; `commit_lsn` is unchanged.

**caduceus v0.2.2.** `codec.Natural` decodes json/jsonb numbers as `json.Number`. Messages have
always carried them as float64 (pgx, and the generic path's `DecodeJSONColumn`), so
`DecodePGColumn` decodes json/jsonb itself through `DecodeJSONColumn` (binary jsonb: strip the
version byte), elements of json[]/jsonb[] included. Pinned by
`TestDecodePGColumnKeepsJSONNumbersAsFloat64`. The database/sql path was unaffected.

**caduceus v0.2.3.** No API Hermod uses changed, and `codec` is untouched, so message values and
CDC positions are as on v0.2.2. caduceus now reads pgx's `statement_cache_capacity`,
`description_cache_capacity` and `default_query_exec_mode` from a DSN (`caduceus.ParseOptions`;
`0` or any mode but `cache_statement` turns the statement cache off) in `Connect`,
`ParsePoolConfig` and `stdlib.Driver`; an unknown mode is now `wire.ErrInvalidConnString`
instead of being ignored. Hermod's paths that pass options in code (`openSQLDB`, txsql,
`openMetadataConn`) go through `pgxutil.DSNOptions(dsn, pooled)`, so the DSN can turn prepared
statements off for a PgBouncer the marker and port probe did not find. Checked against
PgBouncer 1.21 in transaction mode with `max_prepared_statements=0`: no setting fails with
`42P05 prepared statement "caduceus_1" already exists`; either key in the DSN passes.

**Step 4 — MySQL/MariaDB, SQL Server and ClickHouse (done). go.mod no longer requires
go-sql-driver/mysql, microsoft/go-mssqldb or clickhouse-go.** The one exception is MySQL/MariaDB
CDC, which reads the binlog through go-mysql's `canal`; caduceus has no binlog reader. canal
links none of the three old drivers (go-sql-driver stays in the module graph only through
tidb's parser tests).

- **Driver names unchanged**, as for PostgreSQL: `pkg/infra/mysqldriver` registers `"mysql"`,
  `pkg/infra/mssqldriver` `"sqlserver"` and `"mssql"`, `pkg/infra/chdriver` `"clickhouse"`
  (blank-import them). Each wraps caduceus's stdlib driver in `pkg/infra/sqlcompat`, a
  `database/sql/driver` wrapper with three hooks: argument conversion (`CheckNamedValue`), a
  per-result row fixer, and column type names. Every value goes through `Next`, never
  `RowsColumnScanner`, so the fixer sees all of them.
- **Connection strings are rewritten to mean what the old drivers read** (`Normalize` in each):
  - MySQL: `tls=false` when no tls/ssl-mode/sslmode is given (go-sql-driver's default; caduceus
    prefers TLS), `allowPublicKeyRetrieval=true` (else caching_sha2 logins without TLS fail),
    `statementCacheCapacity=-1` (caduceus caches 256 statements per connection, and on MySQL 8
    a cached statement keeps its first parameter types: a JSON column written "7" after a float
    failed with "Invalid JSON text"; it also counts against `max_prepared_stmt_count`).
    go-sql-driver-only keys (`parseTime`, `allowAllFiles`, `compress`, `serverPubKey`, ...) are
    dropped instead of reaching the server as session variables; unknown keys still do.
  - SQL Server: only settings caduceus knows are kept (it refuses unknown ones, go-mssqldb
    ignored them); `encrypt=strict` -> `true`; no `encrypt` and no `TrustServerCertificate`
    -> `TrustServerCertificate=true` (go-mssqldb's default; caduceus verifies and Hermod's own
    default DSN failed TLS).
  - ClickHouse: the first of several comma-separated hosts (caduceus connects to one); keys it
    would forward to the server as unknown settings are dropped.
- **Value shapes kept** (checked side by side on MySQL 8, MariaDB 11, SQL Server 2022,
  ClickHouse 24.8): MySQL DATE/DATETIME/TIMESTAMP are text unless the DSN has `parseTime=true`
  (zero dates included), FLOAT is float32, UNSIGNED BIGINT is uint64 on the text protocol and
  digits on the binary one, YEAR's type name is `YEAR` (caduceus: `UNSIGNED YEAR`). A
  `time.Time` argument is bound as go-sql-driver's string in the DSN's `loc`. ClickHouse
  Decimal text has no trailing zeros (`chdriver.TrimDecimal`, as shopspring wrote it); bool
  arguments are 1/0 and the zero time is the epoch. SQL Server reads were already identical.
- **ClickHouse native paths** use `*clickhouse.Pool` (`chdriver.NewPool`, `NewPoolAddr`). The
  sink coerces each mapped batch value to its column (`chdriver.Coerce`): nil into a non-Nullable
  column is the type's default, a JSON float into an integer column is truncated, `[]any` into
  `Array(T)` element by element, an integer into `DateTime64(p)` is ticks — all as clickhouse-go
  did; caduceus refuses them. A batch that fails is `Abort`ed, which closes its connection (an
  INSERT cannot be taken back) and returns the permit. The sink's INSERT ends in `VALUES`
  itself: caduceus adds it only when the statement has no "VALUES" anywhere, so a table named
  like `order_values` was a syntax error. The source reads rows with `chdriver.Record`.
- **Errors** by code through `mysqldriver.ErrorCode` (`*mysql.Error.Code`) and
  `mssqldriver.ErrorNumber` (`*mssql.Error.Number`); both caduceus types have pointer
  receivers, so a value target in `errors.As` would panic.
- **SQL Server `time.Time` arguments** are bound as `mssql.DateTimeOffset` (caduceus v0.2.4),
  as go-mssqldb sent every time: datetimeoffset with the value's own offset. A plain
  `time.Time` would go as datetime2 in UTC, storing 03:04:05+07:00 as 20:04:05 in a datetime
  column and with +00:00 in a datetimeoffset one (`time_integration_test.go`).
- `internal/factory/mysql_dsn.go` writes the connector DSN itself, in go-sql-driver's
  `FormatDSN` form (`user[:password]@tcp(host:port)/db`, credentials raw, db path-escaped).

**caduceus v0.2.5.** No API Hermod uses changed or went away; `codec` changes are additive
(vector), so message values and CDC positions are as on v0.2.4. Behaviour that reaches Hermod:
- **A PostgreSQL server asking for the password in the clear (`password` auth, or a PgBouncer
  with `auth_type = plain`) is refused** with `wire.ErrCleartextPassword` (wraps
  `ErrRequireAuth`) unless the connection is private: TLS with `sslmode=verify-ca`/`verify-full`,
  GSSAPI encryption, a Unix socket or loopback. Nothing of the password is sent. A DSN with
  `require_auth=password` (or a list containing it) allows it again. md5 and SCRAM are unaffected.
- A `NegotiateProtocolVersion` offering the version already in force is accepted, not a protocol
  violation: logins through PgBouncer and other poolers that send it regardless now succeed.
- A message whose header claims more than 16 MiB grows the read buffer as its bytes arrive
  instead of allocating the claimed length up front.
- A panic in a COPY's source/reader/writer closes the connection instead of leaving it busy.
- Opt-in, unused by Hermod: `PoolConfig.LeakTimeout`/`OnLeak` (root, mysql, mssql pools),
  `mssql.Config.OnNotice`, `mssql.Conn.Cancel` (Attention without closing the connection).

**caduceus v0.2.7 (with storm v2.1.6, which requires it).** go.mod actually pins the untagged
`v0.2.8-0.20261209052228-ef733c483c42`: v0.2.7 plus one commit, "replication: create failover
slots" (caduceus PR #65), which the CDC hardening (#513) needs. Move to the v0.2.8 tag once it is cut. No API Hermod uses changed or went
away; `codec` is untouched, so message values and CDC positions are as on v0.2.5. The storm trees
only change their "generated by" line. Behaviour that reaches Hermod:
- **SQL Server error text names the server, procedure and line** when the server sends them
  (`mssql: error N, severity S, state T, server X, procedure P, line L: msg`). Hermod classifies
  by number (`mssqldriver.ErrorNumber`), so only displayed text changes.
- **ClickHouse `Batch.Send` (the sink's write path) sends its INSERT with `async_insert=0`**
  unless the DSN or settings set it; on ClickHouse 25+ batches no longer wait for the async
  flush. A batch the server still took as async now reports its rows instead of 0.
- Driver watchers (mysql, mssql, clickhouse …) number their exchanges, so a late context
  interruption can no longer time out the next exchange and close a sound connection.
- MySQL text DATETIME and SQL Server row/UTF-16 decoding are faster; values are the same.
- Opt-in, unused by Hermod: `PoolConfig.MaxConnLifetimeJitter` (DSN
  `pool_max_conn_lifetime_jitter`, read by `caduceus.ParsePoolConfig`), `mssql.Error.Retryable`,
  `mssql.IsRetryable`, `mssql.RetryTx`/`Retrier`. The Redis client grew a lot (see the separate
  Redis move).

**Step 5 — Redis (done, on the caduceus pin above). go.mod no longer requires go-redis.** caduceus
`redis` (pure Go, RESP3 with RESP2 fallback, TLS, ACL AUTH, SELECT, pipelines, a pool
plus auto-pipelined shared connections) already had everything Hermod used, so nothing
was added to caduceus. Every user: `pkg/infra/rediskv` (`NewClient(Conn) (*redis.Client,
error)`, `Pool.Get` returns an error too), both Redis sinks, the Redis Set transformation,
Redis Lookup (`clientReader`), the Redis state store and the Redis Stream source
(`stream_reply.go` parses XREADGROUP as a RESP3 map or RESP2 pairs; `BUSYGROUP` by
error kind). Things to know:
- caduceus has **no default read timeout**: a call is bounded only by its context
  (connect by `ConnectTimeout`, 10s). The state store and the stream source, which on
  go-redis had its 3s read timeout, wrap a deadline-less context in 3s (a stream Read
  4s: BLOCK 1s plus 3s). The sinks, Set step and Lookup already ran context-only.
- `Client.Close()` returns nothing; `ErrNil` replaces `redis.Nil`; a reply error is
  `*redis.Error{Kind, Message}`, text `"redis: KIND message"`; a broken connection is
  `*redis.ConnError` (unwraps to the net error).
- Commands that block or change connection state (XREADGROUP, MULTI/EXEC, ...) take a
  pooled connection of their own automatically.
- Tests still use miniredis (a fake server, test-only); it speaks HELLO 3.
- Not added: the stream source still takes only addr and password (no TLS/user/db), as
  before.

**caduceus v0.3.0 and step 6 — Pebble (done). go.mod no longer requires cockroachdb/pebble
directly.** `internal/storage/pebble` is on caduceus's `pebble` module (Pebble v2), required by
pseudo-version because the submodules are untagged. v0.2.8 -> v0.3.0 changed no API Hermod uses;
outside a batch a wide row's `Values`/`RawValues` now borrow a buffer the connection keeps and
are emptied once the rows close, so decode each row before the next query (every caller does).
- **Pebble v2 cannot open format 1**, the format Pebble v1 gave every store Hermod made.
  `NewDB` returns `pebble.ErrFormatTooOld` (caduceus PR #71); `openStore` then runs
  `caduceus/pebble/upgrade.Upgrade`, which links Pebble v1, ratchets the store in place to v1's
  newest format (16, v2 reads from 13) and keeps every key. Not reversible: Pebble v1 < v1.1
  cannot open it afterwards, so a rollback to a Hermod before this change needs the folder
  restored from a backup. `testdata/v1-store` is a real store from the old code.
- The driver refuses `Close` while a batch or iterator is open (`ErrOpenHandles`); use
  `db.Write(ctx, fn)` and `db.Scan`, which release on every path. Commit inside a `Scan` takes
  the store's read lock twice, so `rekeyLegacyTimeKeys` uses an `Iterator` instead.
- Bounds kept: 32 MiB cache (`HERMOD_PEBBLE_CACHE_MB`), 8 MiB memtable, 256 open files,
  `L0CompactionThreshold` 2; v2's defaults already stop writes at two memtables and run one
  compaction. New from the driver: a 10-bit Bloom filter per table and zstd on the two lowest
  levels. Every write is still synced.

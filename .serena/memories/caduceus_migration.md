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

**Still on pgx** (next steps, in order): the metadata pool and `pgxutil.DefaultPooler`
(`*pgxpool.Pool`, shared by sources, sinks and lookups), the snapshot/backfill connection
(`openMetadataConn`), sinks (postgres, pgvector, txsql 2PC), `database/sql` through
`pgx/v5/stdlib`, `sqlutil.DecodePGXValue`/pgvalue.go (pgtype Time/Interval), advisor
(dbdiag pooler, queryplan, preflight, cdcwatch), and scripts. Known caduceus gaps:
simple-protocol query mode (dbdiag pooler, pgxutil/proxy.go) and pgtype value mapping.

Verified on PostgreSQL 16 with `HERMOD_INTEGRATION=1 POSTGRES_DSN=... go test -race
-tags=integration ./pkg/comm/source/postgres/`. Not run here: the PgBouncer tests (need
`PGBOUNCER_DSN`).

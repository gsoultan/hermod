# Change capture pre-flight

`internal/advisor/preflight` answers "will change capture work on this
database?" before a flow ever starts. `POST /api/sources/preflight`
(EditorOnly, vhost checked with `AllowConnectorVHost`) takes `{type, vhost,
config}`; 204 when `use_cdc` is `"false"`, 422 for a type it does not know,
400 when the database cannot be read, as for Test Connection: an unreachable host is the form's problem, not a server fault.

Shape: `Run` reads facts (`readPostgres`, `readMySQL`, `readSQLServer`) into
plain structs, and pure `assess*` functions turn facts into checks. Tests drive
the assessors with facts and need no database; `integration_test.go` covers
the readers against real PostgreSQL and MariaDB.

Rules worth keeping:

- **Read-only, always.** It never creates a slot, publication or grant, and
  never alters a table. Each check carries the fix command for a person to run.
- An existing slot of the flow's name counts as available, so a re-test of a
  running source does not report "no free slots".
- Managed roles count as replication-capable: `rds_replication`,
  `cloudsqlsuperuser`, `azure_pg_admin`. MariaDB's `REPLICATION REPLICA` and
  `BINLOG MONITOR` count for binlog reading, as does `ALL PRIVILEGES`.
- REPLICA IDENTITY: `n`, or `d` without a primary key, is red (updates and
  deletes fail on the publisher). `d` with TOASTable columns is only yellow:
  unchanged large values are absent from updates.
- Azure SQL Database (EngineEdition 5) has no Agent; that is not an error.
- The UI blocks Save on a red check only while CDC is on; polling is always
  allowed (`saveBlockedReason` in `ui/src/lib/preflight.ts`).

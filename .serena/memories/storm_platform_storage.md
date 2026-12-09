# Platform storage on storm (trial: the agents table)

Owner's goal: Hermod's own metadata store (workflows, users, settings, agents …) moves from
hand-written SQL over `database/sql` to storm (`github.com/gsoultan/storm/v2`, the owner's
compile-time ORM, itself on caduceus). Done one table at a time, each proven against real
PostgreSQL and SQLite before the next. Workflow sources and sinks are NOT part of this: they stay
on caduceus directly. MongoDB and Pebble backends are untouched.

**Done: `agents`.** Everything else is still `queries.go` + `sql.go`.

## How the runtime dialect choice works

storm fixes the dialect at `storm generate` time; Hermod picks its database at start-up. So:

- The model is `internal/storage/sql/stormmodel` (plain structs + `Schema`). It describes the
  table **as Hermod already creates it** — Hermod's DDL in `queries.go` and `autoMigrate` still
  own the schema; storm applies no DDL. Nullable columns are pointer fields.
- `scripts/stormgen.sh` generates one tree per engine — `stormgen/pg` (`-dialect postgres`) and
  `stormgen/lite` (`-dialect sqlite`) — and prepends the copyright header. `--check` fails on a
  stale tree. The generator is pinned by go.mod's `tool github.com/gsoultan/storm/v2/cmd/storm`
  line (`go tool storm …`), so it always matches the runtime version.
  Bumping storm is therefore `go get github.com/gsoultan/storm/v2@vX` + `go mod tidy` +
  `scripts/stormgen.sh`, committed together; `scripts/stormgen.sh --check` fails if the tree is left stale.
  (v2.1.4's SQLite decoder also refuses a non-text `id` with an error instead of coercing it.)
  (v2.1.6 only moves its caduceus requirement to v0.2.7; generated code changes only its header line.)
- `storm.go` picks the tree once per store by driver (`newStormTables`). Per table there is a
  small interface (`agentTable`, agents_table.go) with one implementation per engine
  (agents_pg.go, agents_sqlite.go, ~80 lines each). Encoding, validation and error wording stay
  in agents.go, once. That per-engine adapter is the whole cost of the runtime choice; no storm
  change was needed.
- `agentRecord` has the exact field list of each generated `agent.Row`, so rows convert with a
  plain type conversion and a drifted generated package stops compiling.

## Connections

- **SQLite**: storm runs on the store's own `*sql.DB` (`sqlitedrv.NewPool`). Nothing new.
- **PostgreSQL**: storm's decoders need PostgreSQL's binary result format, which a caduceus
  connection must be opened with (`caduceusdrv.Options`); the `database/sql` (pgdriver)
  connections are not. So the store opens a **second, small caduceus pool** (4 conns, 1m idle)
  from the DSN, parsed with `pgxutil.ParseWireConfig` (named `hermod`, pooler markers stripped,
  no server-side statements when a pooler is declared).
  **`NewSQLStorage(db, "pgx")` therefore needs `sql.WithDSN(dsn)`**; without it Init refuses by
  name. `Close()` releases that pool. Both production call sites pass it (cmd/hermod/storage.go,
  infra.go InitSQLStorage).
- Cross-table work that must be one transaction (vhost rename, `renameVHostContents`) still runs
  raw SQL on `*sql.DB` against the same tables. That is fine while a table is touched by both.

## Compatibility facts (proven by TestAgentsSavedBeforeStormStayReadable)

- Hermod's timestamps are `TIMESTAMP` without time zone; storm's model type says timestamptz.
  storm binds UTC and reads UTC, and rows written by the old code read back unchanged, **under a
  non-UTC server TimeZone** (the test sets Asia/Jakarta on a scratch database).
- On SQLite storm writes times as fixed-width `…T…Z` text; rows modernc wrote before still read.
- Generated queries default to `LIMIT 1000`; an unbounded list must say `.Limit(everyRow)`.
- `runtime.ErrNoRow` from Update/Delete maps to `storage.ErrNotFound` (`noRow`).

## MySQL/MariaDB and SQL Server metadata stores do not work, before or after this

`CREATE TABLE … id TEXT PRIMARY KEY` fails on MySQL 8.4 and MariaDB 11 (error 1170) at the first
table, so `--db-type mysql|mariadb` cannot initialise (verified 2026-12-04 on main cdf5c51). There
is no saved MySQL metadata to keep readable, so no MySQL tree is generated; agent calls there
return `storage.ErrAgentsUnsupported`. Fixing the MySQL DDL is a separate job; when it is done,
add `mysql:`/`mariadb:` targets to stormgen.sh (storm has distinct dialects for the two, so the
store would need the server flavour at start-up).

## Next tables

Pick small, self-contained ones next (ai_budgets, ml_quotas). Watch for: atomic increments
(`ai_usage` adds with `x = x + ?`; check storm's server-side setters), upserts
(`ON CONFLICT`/`MERGE` per engine), and anything read inside a raw `*sql.Tx`.

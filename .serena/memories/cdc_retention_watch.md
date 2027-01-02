# Change capture retention watch (`internal/advisor/cdcwatch`)

Finds what keeps change log on a source database for a reader, Hermod's or another program's,
and warns before the disk fills. Read only: fixes are commands shown to a person, never run.
Slots and capture instances are never dropped or changed by Hermod.

- Engines: PostgreSQL slots (`pg_replication_slots` read through `to_jsonb(s)->>'…'` so one
  query works on every version; `inactive_since` only on PG17, so the Watcher remembers when it
  first saw a slot unread), SQL Server capture job + capture instances (`msdb` unreadable →
  `Report.Limited`), MySQL/MariaDB binlog readers (`Binlog Dump%` in PROCESSLIST) and retention.
- Places (`place.go`, `mongodb.go`, `oracle_redo.go`, and `SavedPlace` in each source's `place.go`): MySQL,
  MongoDB and Oracle keep their log for nobody in particular, so the watch judges each Hermod flow's
  *saved place* instead: kind `flow_place`, state `at_risk`, `LeftSeconds` (-1 unknown). Warn at 50%
  of the log's reach used, err at 80%, nothing under 5 min. Only types in `holdsPlace` (`mysql`,
  `mongodb`, `oracle` with LogMiner); type `mariadb` polls. SQL Server is not covered.
  - MySQL: a file is deleted retention seconds after it was *finished*, which is the creation time of
    the next file, read from its FORMAT_DESCRIPTION event over a short replication connection
    (`BinlogCreated`). The file being written is never at risk. A place on another server is not judged.
  - MongoDB: reach = (newest - oldest) x max/size, or `minRetentionHours` if longer.
  - Oracle: share of the kept redo only; Oracle does not say when a backup job deletes, so no time.
    Undatable SCNs fall back to the SCN fraction.
  - A lost place has `Alert: false` (the flow itself raises Changes missing), but one that was already
    warned about sends an ERROR "changes were deleted" instead of "no longer a problem".
  - Missing grant -> `Report.Limited`; any other failure is an error, so a sent warning is not
    cleared by an outage.
- `Registry.SourceLocation` resolves a source to driver + connection string for the watch.
- Hermod's own: slot name prefix `hermod`, walsender app name `hermod-cdc-`, default slot
  `hermod_slot`. `OwnersOf` maps slots/tables/users to sources and flows (respects
  `hermod.SourceUsesCDC`). An orphan Hermod slot says "Safe to drop"; a non-Hermod one warns
  that dropping is permanent.
- Colour (PG): err at >=80% of `max_slot_wal_keep_size`, warn at >=50% or >= WarnBytes or
  `wal_status` unreserved; `lost` is err. Only `Holder.Alert` reaches Home and notifications.
- A slot read but held by a transaction (`blocker.go`, `Holder.BlockedBy`): restart_lsn cannot pass
  the start of the oldest transaction with an xid still open, in ANY database, prepared ones
  included. Measured on PG16: a long SELECT, or an xid that wrote no WAL, does not hold it. Told
  apart from a slow reader by confirmed_flush_lsn: blamed only when under half of the held WAL is
  unconfirmed, at least 16 MB is held and it is open >= 1 min (restart_lsn moves only with the
  ~15 s running-xacts record). Hidden age (-1, no pg_read_all_stats) still names the session. The
  fix matches pid AND backend_xid, so a reused pid is safe. Below the alert size it is a sentence only.
- Creating a logical slot also waits for open writing transactions, so a flow's first start hangs
  behind one; not reported yet.
- `hermod_postgres_slot_lag_bytes` is confirmed-based, not WAL held: GetLag measures,
  `hermod.SlotLagReporter` (forwarded by every source wrapper) names the slot, the runner's health
  check publishes it and removes it when unreachable (`pkg/engine/slot_lag.go`). The stop closes the
  gauge itself: nothing waits for a health check under way, which can hang in the source.
- Watcher: one per API process (started in `api.NewServer`, stopped in `Stop`; `internal/api/cdcwatch.go`).
  Groups sources by `TargetOf` (credential-free `engine|host:port|db`), checks each database once
  per scan over a single pooler-safe probe connection (app name `hermod-cdcwatch`), closed after.
  Several API replicas each run one, so the same alert may come from each (dedupe is per process).
- Alerts go through `Registry.Notifier()` (the registry's own notification service) with an empty
  `storage.Workflow`; channels omit workflow lines/links when `wf.ID == ""`. Levels WARN/ERROR,
  INFO when cleared. Titles come from `Headline`; the UI's `headline()` in `ui/src/lib/cdcWatch.ts`
  must word it identically (Home row = alert title).
- Settings key `cdc_watch_settings` {off, stale_minutes, warn_gb, interval_minutes}; defaults 60 min,
  10 GB, 5 min (interval clamped 1 min–24 h). Admin-only GET/PUT `/api/cdc-watch/settings`.
- API: `GET /api/cdc-watch` (any role, vhost-filtered, no connection made),
  `POST /api/sources/{id}/cdc-check` (EditorOnly; 422 for unsupported types, 502 when the
  database fails; audit SOURCE_CDC_CHECK; sends no alert).
- UI: Diagnosis tab for postgres/mssql/mysql/mariadb/mongodb/oracle (`SourceDiagnosisTab`): `ChangeCapture`
  first, then the PG-only connection diagnosis. Home "Needs you" rows via `cdcAttention`
  (one per database, before the other rows), Connections badge via `cdcBadge`, settings card on
  Settings › Connectivity (`CdcWatchSettingsCard`, rendered by SettingsPage, not ConnectivityTab).
- Integration test: build tag `integration`, env CDCWATCH_PG_DSN, CDCWATCH_MYSQL_DSN,
  CDCWATCH_MYSQL_READER, CDCWATCH_MONGODB_URI, CDCWATCH_ORACLE_DSN (+ ORACLE_PURGE_CMD). Names of
  their own on purpose: the place tests delete the binlog and roll the oplog, which breaks source
  tests running in parallel on the same server, so CI runs them in a separate step.
- Oracle archive space (`oracle.go`, `KindArchiveArea`; the redo reach and places are in
  `oracle_redo.go`, and one report carries both): only sources `readsRedo` says use LogMiner are watched.
  Full = (SPACE_USED - SPACE_RECLAIMABLE) / SPACE_LIMIT, warn 85, err 97 (Oracle's own alert levels).
  States `filling`, `full`, `off`. Each V$ view is read on its own, so a missing grant hides only its
  part (`Report.Limited`). An optional area or destination beside a working one never alerts. A plain directory has no free-space figure: reported OK, and says so.
  - **A full area refuses every login but SYSDBA's with ORA-00257**, found only on a real server:
    `archiverStuck` turns that failed ping into the `full` alert, and `Report.Unseen` stops
    `alertChanges` from calling earlier problems cleared. A view without its grant does the same for
    its own holders; any other read error fails the whole check. In go-ora it is `*network.OracleError`.
  - After `log_archive_dest_1` points at the recovery area its BINDING is OPTIONAL, yet it stops the
    database when it is the only one: `stops()` looks at the other destinations too.
  - Test: `CDCWATCH_ORACLE_DSN`, `CDCWATCH_ORACLE_STATE`. To reach `filling`, set
    `db_recovery_file_dest_size` to SPACE_USED * 10/9; to reach `full`, write redo and switch logs.

# Change capture retention watch (`internal/advisor/cdcwatch`)

Finds what keeps change log on a source database for a reader, Hermod's or another program's,
and warns before the disk fills. Read only: fixes are commands shown to a person, never run.
Slots and capture instances are never dropped or changed by Hermod.

- Engines: PostgreSQL slots (`pg_replication_slots` read through `to_jsonb(s)->>'…'` so one
  query works on every version; `inactive_since` only on PG17, so the Watcher remembers when it
  first saw a slot unread), SQL Server capture job + capture instances (`msdb` unreadable →
  `Report.Limited`), MySQL/MariaDB binlog readers (`Binlog Dump%` in PROCESSLIST) and retention.
- Places (`place.go`, `mongodb.go`, `oracle.go`, and `SavedPlace` in each source's `place.go`): MySQL,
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

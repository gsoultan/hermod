# Change capture retention watch (`internal/advisor/cdcwatch`)

Finds what keeps change log on a source database for a reader, Hermod's or another program's,
and warns before the disk fills. Read only: fixes are commands shown to a person, never run.
Slots and capture instances are never dropped or changed by Hermod.

- Engines: PostgreSQL slots (`pg_replication_slots` read through `to_jsonb(s)->>'…'` so one
  query works on every version; `inactive_since` only on PG17, so the Watcher remembers when it
  first saw a slot unread), SQL Server capture job + capture instances (`msdb` unreadable →
  `Report.Limited`), MySQL/MariaDB binlog readers (`Binlog Dump%` in PROCESSLIST) and retention.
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
- UI: Diagnosis tab for postgres/mssql/mysql/mariadb (`SourceDiagnosisTab`): `ChangeCapture`
  first, then the PG-only connection diagnosis. Home "Needs you" rows via `cdcAttention`
  (one per database, before the other rows), Connections badge via `cdcBadge`, settings card on
  Settings › Connectivity (`CdcWatchSettingsCard`, rendered by SettingsPage, not ConnectivityTab).
- Integration test: build tag `integration`, env CDCWATCH_PG_DSN, CDCWATCH_MYSQL_DSN,
  CDCWATCH_MYSQL_READER.
- Oracle (`oracle.go`, `KindArchiveArea`): only sources `readsRedo` says use LogMiner are watched.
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

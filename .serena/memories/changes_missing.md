# Changes missing: a CDC log that moved on

A source whose log no longer holds the changes it was due to read next returns
`*hermod.ChangesMissing` (root `gap.go`, matches `hermod.ErrChangesMissing`)
instead of skipping ahead or retrying forever. Nothing resumes past a gap until
a person chooses, on the flow page.

- Detection per engine:
  - SQL Server (`pkg/comm/source/mssql/gap.go`): last LSN read < `fn_cdc_get_min_lsn`.
    It used to move up to the oldest kept change silently.
  - MySQL (`pkg/comm/source/mysql/gap.go`): resumed binlog file older than the
    first `SHOW BINARY LOGS` row. It used to fail with error 1236, retried as an outage.
  - PostgreSQL (`pkg/comm/source/postgres/slot_lost.go`): slot `wal_status = 'lost'`,
    `invalidation_reason` (17) or `conflicting` (16) via `to_jsonb`. PG16 marks every
    invalidated logical slot conflicting, so `lost` wins when naming the cause.
  - Failover (`pkg/comm/source/{mysql,postgres}/failover.go`): the source saves
    the server it reads in its state. MySQL: `@@server_uuid`, or `server_id N` on
    MariaDB (no uuid; error 1193); a resumed position on another server is a gap,
    accepted by `server:<new>`, continuing from the new server's current position.
    PostgreSQL: state `{server: "system N, timeline T", slot}`; a *persistent* slot
    it read before that is now absent is a gap (a non-persistent slot is dropped on
    every stop, so not). Without that the source made a fresh slot at the WAL head.
    The server is remembered only after the slot is in place, and a slot dropped
    because a lost-slot gap was accepted does not count as vanished.
  - `ChangesMissing.Fix` carries the source's own advice; the card shows it instead
    of the per-engine "keep the log longer", which is wrong for a failover.
  - Source state is written only when it changed (`statefulSource.saveState`):
    state fixed while a flow runs would otherwise cost a write per acknowledgement.
    `init` holds `MySQLSource.mu`, and `log` takes it: use `logLocked` there.
- `ChangesMissing.Key()` is what accepting records (`Accept`, else `OldestKept`).
  A lost slot's OldestKept is the WAL head, which moves, so it is keyed on the
  last confirmed LSN. Alerts and the engine log dedupe on Key too.
- Engine: `Runner.reportGap` sets status `error:changes_missing` and the health
  tick must not reset it (`SetEngineStatusUnless`). Not an engine error for restarts.
- Registry (`internal/engine/registry/changes_missing.go`): keeps the gap in
  setting `changes_missing:<workflow id>`, alerts once per Key (ERROR level).
  `AcceptChangesMissing` writes `gap_accepted_lsn` = Key into the source config;
  the factory passes it to each source's `SetAcceptedGap`. One-shot by nature:
  a later gap has a different Key.
- PostgreSQL acceptance drops the lost slot and makes it again; that drop is the
  only automatic slot drop and needs the exact accepted LSN. The hub stream is a
  separate PostgresSource (`newHubStream`), so the accepted value is copied to it.
- API: `GET /api/workflows/{id}/changes-missing` (204 when none),
  `POST .../resolve {choice: reread|continue}` (Editor). Re-read restarts the flow
  and retries `TriggerSnapshot` for the table.
- UI: `ChangesMissingCard` on the flow page; Home row "stopped: changes are
  missing"; status label "Changes missing".
- Tests on real servers: `gap_integration_test.go` (MySQL/MariaDB, purge),
  `slot_lost_integration_test.go` (needs `max_slot_wal_keep_size` small), and
  `failover_integration_test.go` in both packages (a saved state naming another
  server, a dropped persistent slot).
- A workflow start reads its sources fresh from storage (`Registry.sourceToStart`),
  falling back to the cache only when storage is unreachable. The cache held the
  state from its first fill, so stop/start in one process skipped changes.
- Resolving stops the engine with `StopEngineWithoutUpdate`; `StopEngine` also
  switches the flow off in storage.

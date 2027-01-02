# CDC data-loss tests (real failures, real servers)

`pkg/comm/source/{postgres,mysql}/dataloss_integration_test.go`, build tag `integration`,
need `HERMOD_INTEGRATION=1` and `POSTGRES_DSN` / `MYSQL_DSN`.

- Shape: the test re-executes its own binary as the Hermod process (`TestDataLossConsumer`,
  `TestMyDataLossConsumer`), which reads with four workers acknowledging out of order, writes
  each row to a sink table, and saves source state like the engine. The parent writes known
  rows, causes the failure (SIGKILL, slot drop/invalidate, publication change, failover,
  binlog purge, network fault), and asserts every row reaches the sink or a gap is reported.
  A silent miss fails as "DATA LOSS ... nothing was reported".
- The sink is reached directly, never through the fault relay: a sink write stuck behind a
  frozen relay looks exactly like lost data.
- Network faults: `internal/testutil/faultrelay` (Partition = freeze, Cut, RefuseAll, Retarget
  for failover behind one address).
- Optional: `POSTGRES_STANDBY_DSN` (a streaming standby it promotes, so recreate it per run),
  `MYSQL_FAILOVER_DSN` (a second server). Slot invalidation needs a small
  `max_slot_wal_keep_size` (the tests skip otherwise).
- Through a proxy: point `POSTGRES_DSN` at nextar's pgproxy (argus-dbproxy) with replication
  connections allowed; all PostgreSQL cases pass the same way.
- Baseline bugs these found: PG initial load skipped after a crash mid-load; slot dropped or
  invalidated while streaming only logged; table removed from publication silent; partition
  hang. MySQL: binlog position confirmed mid-transaction and by the highest ack (now the
  `ackQueue`, resuming only at `OnPosSynced` safe points), initial load skipped after a crash,
  purge or failover during an outage only failing inside canal, init hang on a partition.
- After `r.kill()` the server's walsender can hold the slot for a moment (it learns of the
  dead connection on its own time), so a drop right away fails with 55006 (object_in_use).
  Drop a slot "while Hermod is down" through `r.dropSlotWhileDown()`, which waits for
  `active = false` first; never `pg_drop_replication_slot` straight after `kill`.
- canal.Close calls `OnPosSynced` itself (nil header, forced) on the closing goroutine, without
  waiting for the reader. The MySQL handler ignores that call: it raced the reader's `opened`
  flag, and mid-transaction it saved the BEGIN as the resume position (`begin_event_test.go`).
- "Slot is active" does not mean "slot captures". PostgreSQL shows a slot as active while it is
  still being created, with `confirmed_flush_lsn` NULL, and never streams a row committed in that
  window. `waitSlot` needs both; `TestDataLossRigWaitsForTheSlotToCapture` holds creation open to
  prove it. "DATA LOSS: 1 of 1 rows" right after a start was this race, not a loss in Hermod.

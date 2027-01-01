# Sources that poll

MariaDB, YugabyteDB, DB2, Cassandra, ScyllaDB, SQLite, ClickHouse, and Oracle unless
`cdc_method` is `logminer`, have no change log reader. `use_cdc` on means "poll"; **off means the
source reads nothing by itself** (Read waits for a snapshot or the context), the opposite of what
"CDC vs polling" suggests. `id_field` and `poll_interval` are read only while it is on.

- `ui/src/lib/polling.ts` is the one list (`pollsForRows`) and the one set of words
  (`pollingLimits`); `PollingLimits` shows them on the source form and the Diagnosis tab.
- No `id_field` (not SQLite, which uses rowid): the cursor never moves, so the first row is read
  again and again, and later tables are never reached (Read restarts at the first).
- Skipped by design: updates, deletes, a lower id committed after a higher one, ties. Cassandra and
  ScyllaDB cannot sort. SQLite reuses the rowids of deleted newest rows without AUTOINCREMENT.
- Not fixed: the first poll uses `sqlutil.BuildFirstRowQuery`, which has no ORDER BY, so a table
  that already has rows starts at whichever row the database returns, and lower ids are skipped.
- For MariaDB changes, the `mysql` source type reads the binlog and works with MariaDB.

# MySQL failover by GTID

`pkg/comm/source/mysql/gtid.go`. State key `gtid_set` beside `binlog_file`/`binlog_pos`/`server`.
With `gtid_mode = ON` the reader starts from the set (`StartFromGTID`), on the same server or
another; otherwise by file and offset, where a changed `server_uuid` is a gap.

- **The source keeps its own set** (`ackQueue.executed`), not canal's: canal leaves out compressed
  transactions (the XID inside a payload carries no set) and has none when started by position.
- **A GTID is recorded only when the transaction is over and all its rows are acknowledged.** Over
  means XID, a rotation, or the next GTID event. Not any synced query: a SAVEPOINT is one, with
  rows still to come. Not canal's Close either (nil header). A DDL is recorded when the next
  transaction starts; statements canal cannot parse (CREATE TRIGGER) never reach OnPosSynced.
- **Never leave a hole in the set**: once purged it looks like a missed change.
- `planGTID` is pure. Order matters: own-uuid GTIDs the server lacks = rewound (it will reuse the
  numbers); nothing in common = unrelated (following it would replay its whole history);
  `gtid_purged` not covered = purged. Otherwise GTIDs the server lacks are dropped from the set
  with a WARN, so a replica that was only behind still delivers them.
- `gtid_owned` counts as executed: a transaction reaches binlog readers before it is committed.
  Read owned before executed.
- **A state from before GTIDs** (`gtidFrom`): the server's set is taken, then its position, and the
  set is reported only once the source has read up to that position.
- An empty set is never passed to canal, which then reads the oldest binlog, and never saved.
- Tagged GTIDs (MySQL 8.3) do not parse in go-mysql v1.9.1: falls back to file and offset.
- `m.acks.executed` is assigned last in `init`: a set kept from a start that failed would count
  unread changes as read.
- MariaDB has no `gtid_mode` and its GTIDs differ; not followed.
- Tests: `gtid_integration_test.go` (two real servers, `MYSQL_GTID_DSN`, `MYSQL_GTID_REPLICA_DSN`,
  `MYSQL_GTID_REPLICA_SOURCE`; they reset both servers' binlogs). CI starts the pair in its own step.
- Pre-flight warns when `gtid_mode` is not ON.

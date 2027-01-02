# MySQL change capture

With change capture on, a MySQL source reads the server's binary log. **Test Connection** checks
that the server and the account are ready for it, and gives the command for anything that is not.

## Failover to a replica

Point the source at an address that follows the primary: a virtual IP, a DNS name or a proxy.

**With GTIDs on (`gtid_mode = ON` on every server), the flow goes on by itself.** Hermod remembers
which transactions it has read, and asks the new primary for the rest. Nothing is skipped; a few
changes may arrive twice. A flow that was running before GTIDs were turned on, or before Hermod
kept them, starts using them once it has caught up.

**Without GTIDs, the flow stops with *Changes missing*.** A binary log file and position mean
nothing on another server, so Hermod waits for someone to choose: re-read the tables, or continue
from the new server's current position.

Turn GTIDs on without a restart, one line at a time on every server before the next line, then put
`gtid_mode = ON` and `enforce_gtid_consistency = ON` in `my.cnf`:

```sql
SET GLOBAL enforce_gtid_consistency = ON;
SET GLOBAL gtid_mode = OFF_PERMISSIVE;
SET GLOBAL gtid_mode = ON_PERMISSIVE;
SET GLOBAL gtid_mode = ON;
```

| What the new server looks like | What Hermod does |
| :--- | :--- |
| It has everything Hermod read | Goes on from the next change. |
| It is still behind when the address moves | Goes on, and delivers the rest as the replica applies it. |
| It never received the old primary's last changes | Goes on, and logs a warning with their GTIDs. Hermod already delivered them, so a destination may hold rows the new primary does not. |
| It purged binary logs Hermod had not read | *Changes missing*. Set `binlog_expire_logs_seconds` the same on all servers. |
| It shares no transactions with the old one | *Changes missing*: the address probably leads to the wrong server. |
| It was restored from a backup, or its binary logs were reset | *Changes missing*: it numbers new changes the same as ones already read. |

Not covered: MariaDB, whose GTIDs work differently, and MySQL's tagged GTIDs (8.3 and later). Both
behave as without GTIDs.

Each case above except the last two rows is reproduced against two real servers by
`pkg/comm/source/mysql/gtid_integration_test.go`; those two are unit-tested.

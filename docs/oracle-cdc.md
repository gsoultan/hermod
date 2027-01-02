# Oracle CDC

The Oracle source captures changes in one of two ways, chosen by **Change capture method** on the
source form (config key `cdc_method`):

| Method | `cdc_method` | Sees | Needs |
| :--- | :--- | :--- | :--- |
| Incremental polling (default) | `incremental` or empty | inserts only | an increasing column (`id_field`) |
| LogMiner | `logminer` | inserts, updates and deletes, with before and after images | archive logging, supplemental logging, LogMiner grants |

Incremental polling reads each table for rows above the last `id_field` value seen. A row changed
after it was read is never re-emitted, and a deleted row is never retracted. Use LogMiner when
updates and deletes matter. A row whose transaction commits after one with a higher ID is skipped
too, as are rows that were already in the table with a lower ID than the first one read. With no
`id_field` set, the same row is read over and over. The source form and its
Diagnosis tab say so.

## LogMiner

### Database setup

Run once as a DBA. On a multitenant (CDB) database, the database-level statements run in `CDB$ROOT`.

```sql
-- Archive logging, so redo the reader has not reached yet is kept (the database must be MOUNTed).
SHUTDOWN IMMEDIATE
STARTUP MOUNT
ALTER DATABASE ARCHIVELOG;
ALTER DATABASE OPEN;

-- Minimal supplemental logging for the database.
ALTER DATABASE ADD SUPPLEMENTAL LOG DATA;

-- Full row images for every captured table.
ALTER TABLE APP.ORDERS ADD SUPPLEMENTAL LOG DATA (ALL) COLUMNS;
```

Without `(ALL) COLUMNS` an update's redo holds only the columns it changed, so the before and after
images would be incomplete. Test Connection checks both settings, and names the statement that fixes
whichever is missing.

### Grants

```sql
GRANT CREATE SESSION, LOGMINING TO hermod;
GRANT EXECUTE ON DBMS_LOGMNR TO hermod;
GRANT SELECT ANY TRANSACTION TO hermod;
GRANT SELECT ON V_$DATABASE TO hermod;
GRANT SELECT ON V_$LOGMNR_CONTENTS TO hermod;
GRANT SELECT ON V_$LOG TO hermod;
GRANT SELECT ON V_$LOGFILE TO hermod;
GRANT SELECT ON V_$ARCHIVED_LOG TO hermod;
-- for the archive space warnings
GRANT SELECT ON V_$RECOVERY_FILE_DEST TO hermod;
GRANT SELECT ON V_$ARCHIVE_DEST TO hermod;
-- and SELECT on each captured table, for its column list and the initial load
GRANT SELECT ON APP.ORDERS TO hermod;
```

### Where to connect

- **To the PDB itself** (Oracle 21c and later): leave **Pluggable database** empty. LogMiner finds
  the redo logs on its own.
- **To `CDB$ROOT`** (Oracle 19c multitenant): connect as a common user (`C##HERMOD`) with the grants
  above plus `SET CONTAINER`, and set **Pluggable database** (`pdb_name`) to the PDB to capture.
  Hermod registers the online and archived log files for each window itself.
- **To a non-CDB database**: leave **Pluggable database** empty. Hermod registers the log files
  itself.

### Settings

| Key | Meaning |
| :--- | :--- |
| `tables` | Comma-separated `OWNER.TABLE` names. A bare `TABLE` belongs to the connecting user. Names are folded to upper case, as Oracle folds unquoted names. |
| `pdb_name` | The PDB to capture when connected to `CDB$ROOT`. |
| `initial_load` | `true` emits each table's rows as of the start SCN (a flashback query) as `snapshot` messages before the first change. |
| `poll_interval` | How long to wait between reads of the redo when there is nothing new. Default `5s`. |

### What a message carries

`operation` is `create`, `update` or `delete`. `before` holds the row before an update or delete,
and `after` holds the row after an insert or update. The after-image of an update is the whole row:
the before-image with the changed columns replaced. `schema` is the owner and `table` is the table
name.

Numeric columns are JSON numbers. `DATE` and `TIMESTAMP` values are ISO 8601 text
(`2026-10-11T07:30:18`, with `.ffffff` for timestamps). Everything else is the text Oracle's
`DBMS_LOGMNR.MINE_VALUE` returns.

Metadata: `oracle_scn` (the change), `oracle_commit_scn` and `oracle_xid` (its transaction).

### Delivery and restarts

Changes are emitted when their transaction commits, in commit order. A rolled-back transaction emits
nothing, and a statement undone by `ROLLBACK TO SAVEPOINT` is dropped.

The saved position is the SCN of the oldest change still open when the last fully acknowledged
transaction committed, together with that transaction's commit SCN. A restart mines from there and
skips transactions already delivered, so a long transaction that was open when Hermod stopped is
still delivered whole. Delivery is at least once: a transaction that was partly acknowledged when
Hermod stopped is delivered again in full.

If the saved SCN is no longer in the online or archived logs (a backup deleted them before Hermod
caught up), the flow stops with *Changes missing* rather than skipping the gap. The flow page says
which changes are gone, and an Editor chooses: re-read the tables and continue, or continue with the
gap. Either way mining goes on from the oldest SCN after which no log is missing; a log deleted in
the middle counts, because LogMiner cannot mine across it. A transaction that was open across the gap
arrives with only the changes made after it. To keep redo longer, have the backup job delete only
older logs, such as RMAN's `DELETE ARCHIVELOG ALL COMPLETED BEFORE 'SYSDATE-7'`.

A stopped flow is flagged before that happens, once its saved SCN is more than halfway back through
the redo that is still kept. See
[When a stopped flow is about to lose its place](connectors.md#when-a-stopped-flow-is-about-to-lose-its-place).

Hermod reads what `V$ARCHIVED_LOG` lists. Archived files removed by hand, outside RMAN, are still
listed until `CROSSCHECK ARCHIVELOG ALL` runs, and until then the flow shows Oracle's own error.

### Archive space

LogMiner needs archive logging, and archived redo needs room. When the place it goes to is full,
every change on the database waits and only SYSDBA can log in (`ORA-00257`). Hermod checks each
database a LogMiner source reads every few minutes and shows the result on the source's
**Diagnosis** tab, on Home and in the notification channels:

| Found | Shown as |
| :--- | :--- |
| Recovery area at least 85% full | Warning |
| Recovery area at least 97% full | Error |
| A destination that cannot be written, with no other working or marked `MANDATORY` | Error |
| `ORA-00257` when Hermod logs in | Error |
| An optional destination failing, or an optional recovery area filling up, while another works | On the Diagnosis tab only |
| Archive logging off | On the Diagnosis tab only |

The percentage leaves out what Oracle can delete by itself (`SPACE_RECLAIMABLE`); 85% and 97% are
the levels Oracle raises its own alerts at. If archived redo goes to an ordinary directory instead
of a recovery area, Oracle does not report how full that disk is, so Hermod can only warn once
writing fails: watch that disk on the server.

To free space, back up archived redo with RMAN to a disk outside the recovery area
(`BACKUP FORMAT '/another/disk/%U' ARCHIVELOG ALL DELETE INPUT`): without `FORMAT` or a configured
channel the backup goes into the recovery area itself. Make sure the flow has caught up first. Redo deleted before Hermod reads it is lost to the flow.

### Limits

- **Large objects are not captured.** `CLOB`, `BLOB`, `NCLOB`, `LONG`, `XMLTYPE`, `JSON` and `BFILE`
  columns are left out of the row images, because `MINE_VALUE` cannot read them.
- **Column names** must be plain identifiers (letters, digits, `_`, `$`, `#`). A column with another
  name is left out.
- **DDL**: when a captured table's definition changes, Hermod reads its columns again after the
  mining window that contains the change. Changes in that same window are decoded with the old column
  list.
- **Throughput**: each column is read through `MINE_VALUE`. That is simple and exact, but slower than
  parsing the redo SQL. It suits tables changing at hundreds of rows a second, not tens of thousands.

## Testing

`pkg/comm/source/oracle/logminer_integration_test.go` and
`internal/factory/oracle_logminer_reachability_test.go` run against a real Oracle:

```bash
docker run -d --name oracle -p 1521:1521 -e ORACLE_PASSWORD=oracle \
  -e APP_USER=hermod -e APP_USER_PASSWORD=hermod gvenzl/oracle-free:23-slim-faststart
# then enable ARCHIVELOG and supplemental logging and grant the privileges above

HERMOD_INTEGRATION=1 \
ORACLE_DSN='oracle://hermod:hermod@127.0.0.1:1521/FREEPDB1' \
ORACLE_ROOT_DSN='oracle://system:oracle@127.0.0.1:1521/FREE' \
  go test -tags=integration -run LogMiner ./pkg/comm/source/oracle/
```

`TestOracleArchiveAreaOnARealDatabase` in `internal/advisor/cdcwatch` checks the archive space
report with `CDCWATCH_ORACLE_DSN`; set `CDCWATCH_ORACLE_STATE` to the state a DBA put the area in
(`reading`, `filling`, `full` or `off`).

The missing-changes test also deletes archived redo, which only SYSDBA can do. Set
`ORACLE_PURGE_CMD` to a shell command that does it, such as RMAN's
`delete noprompt archivelog all;`; without it that test is skipped. Never point it at a database
whose archived logs matter.

They are not run in CI: Oracle Free needs about 2 GB and a slow first boot.

# PostgreSQL CDC

Replication slots and publications.

## PostgreSQL CDC: Replication Slots & Publications

When using a PostgreSQL source in CDC mode, Hermod relies on a logical **replication slot** and a **publication**. The Source form now helps you reuse existing objects instead of guessing names:

- **Discovery**: Opening the **Slot Name** or **Publication** dropdown queries the connected database (`pg_replication_slots`, `pg_publication`, `pg_publication_tables`) and lists what already exists. Publications that already cover your configured tables are highlighted.
- **Choose or Create**: Pick an existing slot/publication from the list, or type a new name — Hermod will automatically create it on startup if it does not exist.
- **Defaults**: If both fields are left blank, Hermod falls back to the safe defaults `hermod_slot` and `hermod_pub`.

This is backed by the API endpoint `POST /api/sources/discover/replication`, which accepts `{ "type": "postgres", "config": { ... } }` and returns the available `slots` and `publications`.

> **Requirement**: The database must have `wal_level = logical` and the connecting user must have replication privileges for slot creation to succeed.

## Many workflows on one source, and PgBouncer

Every workflow that uses the same PostgreSQL source shares one connection pool per Hermod
worker. It is capped at 50 connections unless the source form's **Max connections** field
(or `pool_max_conns` in a connection URI) says otherwise. Size it to what the database or
PgBouncer's `default_pool_size` can serve, not to the number of workflows: a workflow that
finds the pool busy waits for a connection.

- **Polling** reads a poll's rows in full and gives the connection back before handing
  them to the workflow, so a slow sink never holds a database connection. The first poll
  waits a random part of the poll interval, at most 10 seconds, so workflows started
  together do not all query the source at the same instant.
- **Lookups keep connections free.** Hermod learns how many server connections it really
  gets: a `SELECT 1` canary runs every 5 seconds on a connection of its own, and when it has
  to queue, the queries Hermod has running are its share. Source polls and Execute SQL steps
  then use at most three quarters of that share, so DB Lookups always find a connection. A
  lookup that still has to wait for one waits its turn instead of failing the message, and
  its error names the workflows holding the database. `pool_lookup_reserve=N` in the
  connection string sets the reserve explicitly.
- **PgBouncer is found automatically.** When the pool opens, Hermod asks the server which
  port it listens on. A server on a different port from the one dialled means a proxy in
  between (PgBouncer, Pgpool-II or a forwarded port), and the pool then runs without
  server-side prepared statements, which transaction pooling breaks. The **PgBouncer**
  choice on the form defaults to **Detect automatically**; choosing **Used** or **Not
  used** (`pgbouncer=true` or `false`) turns detection off.
- **Connections that were dropped are replaced.** PgBouncer (`client_idle_timeout`), a firewall
  or NAT can drop an idle connection without telling Hermod, and the next query on it is answered
  with `connection reset by peer`. A DB Lookup that only reads reconnects and runs once more by
  itself. The pool DB Lookup and Execute SQL use closes a connection unused for 30 seconds and
  replaces any connection after 30 minutes. If something on the way has a shorter limit, set
  **Close idle connections after** (`pool_max_conn_idle_time`) below it; **Replace connections
  after** is `pool_max_conn_lifetime`. An Execute SQL step is never run again by itself, because
  it may write.
- **CDC through PgBouncer** works with PgBouncer 1.23 and later, which passes a
  replication connection to the server unpooled. An older PgBouncer refuses it, and
  Hermod says so: upgrade it, or give the CDC source a direct connection string.

### Diagnosing a source database

A PostgreSQL source's page has a **Diagnosis** tab (`POST /api/sources/{id}/diagnosis`, Editor
and up, audit `SOURCE_DIAGNOSIS`). It only reads, in a read-only transaction with a 5 second
statement timeout, and shows:

- how Hermod reaches the database: directly, or through a pooler, found by itself when the
  server's `port` differs from the port Hermod dials;
- Hermod's own queries on the database right now, by `application_name` (`hermod`,
  `hermod-sql-steps`), with what each waits on and for how long;
- checks for locks (who blocks whom), queries running over 5 minutes, sessions idle in a
  transaction over a minute, wait events, and how close the server, role and database are to
  their connection limits;
- PgBouncer's own pool figures (`SHOW POOLS`, `SHOW DATABASES`) when the source goes through
  PgBouncer and its user is in `stats_users` or `admin_users`. When PgBouncer refuses, the check
  says so with the SQLSTATE and nothing else depends on it.

Query text is never shown: only its first SQL keywords, because query text can hold personal
data. Without `pg_read_all_stats` (or `pg_monitor`) PostgreSQL hides other users' sessions; the
tab then says which grant would show them.

### Many CDC workflows on one slot

A replication slot admits one reader, PostgreSQL allows ten slots and ten walsenders by
default, and every slot decodes the whole WAL again. So CDC workflows on one database that
name the **same slot** (the default, `hermod_slot`, does) share one replication stream in
each Hermod worker:

- One replication connection reads the slot and hands each workflow the changes on its own
  tables. The publication covers every table any of those workflows follows; a workflow
  joining with new tables widens it.
- The slot is confirmed past a change only once every workflow it went to has acknowledged
  it.
- **A workflow that stops does not lose changes.** While it is stopped, the slot is held
  where it stopped. When it starts again the stream replays from there, and each workflow
  skips the transactions it already acknowledged, so only the returning workflow gets what
  it missed. The server keeps WAL while the slot is held, so the hold ends after 24 hours. A
  workflow that starts again after that stops with *Changes missing* instead of going on
  without what happened meanwhile; re-read its tables, or continue with the gap. The hold
  lives in the worker's memory: a workflow that must not miss changes while it is stopped for
  long, or across a worker restart while the others go on, names a slot of its own.
- After a **worker restart** every workflow resumes from the slot's confirmed position, the
  earliest any of them needed, so a workflow that was ahead may get some changes twice.
- Workflows on one slot must use the same publication. An initial load runs only for the
  workflow that creates the slot.

A workflow that needs a position of its own names its own slot; it then gets a replication
connection of its own, as before.

## Column values in snapshot, polling and sample messages

Rows read outside the replication stream (the initial snapshot, polling, Sample and
ExecuteSQL), and rows a lookup or SQL step reads through `database/sql`, carry each column as
follows:

| Column type | In the message |
| :--- | :--- |
| `numeric` | A bare JSON number with every digit kept (`1200.50`); `NaN`, `Infinity` and `-Infinity` as those strings |
| `interval` | PostgreSQL's own text, such as `"1 day 02:00:00"` or `"1 year 2 mons"` |
| `time` | `"08:30:00"`, the fraction only when there is one |
| `inet` | With its prefix length: `"10.0.0.1/32"` |
| `macaddr` | `"08:00:2b:01:02:03"` |
| infinite `date` / `timestamp` | `"infinity"` or `"-infinity"` |
| `bit`, ranges, `tsvector`, `"char"` and other types | PostgreSQL's own text |
| arrays | A JSON list of the element values above; a multidimensional array is flattened, `{{1,2},{3,4}}` becomes `[1,2,3,4]` |

## What happens when something goes wrong

Every case below is reproduced against a real server by
`pkg/comm/source/postgres/dataloss_integration_test.go`: it writes known rows, causes the
failure, and checks that every row reaches the sink or the flow stops and says why.

| Condition | What Hermod does |
| :--- | :--- |
| Hermod killed (once, repeatedly, mid-transaction, while writes go on) | Resumes from the slot's confirmed position; nothing is lost, some changes may come twice. |
| Hermod killed during the initial load | The load runs again on the next start (its state says it did not finish). |
| Walsender terminated, connection cut | Reconnects and resumes from the slot. |
| Sink down | Nothing is confirmed until the sink takes it; resumes when it is back. |
| Network partition (nothing arrives, nothing closes) | The stream is declared silent and reconnected; with `wal_sender_timeout = 0` after 2 minutes. Each reconnect attempt is bounded, so a metadata connection stuck in the partition cannot hang it. |
| Server unreachable | After three failed reconnects in a row the flow shows the error, and keeps retrying. |
| Slot invalidated (`max_slot_wal_keep_size`, PostgreSQL 18 idle timeout), while running or stopped | *Changes missing*. |
| Slot dropped, while running or stopped, even with Hermod's saved state lost | *Changes missing*. Hermod records the slots that read a publication in the publication's comment, so it knows the slot existed. |
| Failover to a standby without the slot | *Changes missing*. On PostgreSQL 17 and later Hermod creates slots with `failover = true`: turn on `sync_replication_slots` on the standby and list it in `synchronized_standby_slots`, and the slot is there after a failover. |
| A table taken out of the publication, or the publication dropped | *Changes missing*: PostgreSQL never sends a change to a table that was not published when it was made. The publication is put right after the choice. |
| A workflow on a shared slot stopped past the 24 hour hold | *Changes missing* when it starts again. |
| Connection proxy that refuses replication connections (SQLSTATE `0A000`) | The error says to turn on replication connections on the proxy's pool. |


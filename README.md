# Hermod

**Real-time Postgres CDC to 40+ destinations, with a visual pipeline editor. One Go
binary, self-hosted, running locally in about a minute.**

No JVM, no Kafka cluster required, no per-row cloud bill. `./scripts/dev.sh` brings up
Postgres, the API, a worker and the UI, and completes first-run setup for you.

Where it fits: managed ELT (Fivetran) and open-source ELT (Airbyte) are
batch-scheduled and measure freshness in minutes. Real-time CDC services (Estuary)
are sub-second but not self-hostable. Stream processors (Redpanda Connect, NiFi)
have no visual pipeline editor or need a JVM. Hermod is the self-hosted overlap:
sub-second Postgres CDC, in-pipeline windowing and transforms, and a DAG you can see.

If you need 600 connectors, use Airbyte. If you need durable multi-day workflow
orchestration, use Temporal. If you need one binary that tails a Postgres WAL and
lands it somewhere else, in order and without a cluster, that is this.

### Maturity, up front

Hermod covers a lot of surface, and that surface is **not uniformly deep**. Connectors
are tiered — GA, Beta, Experimental — in
[Connector maturity tiers](docs/connectors.md#connector-maturity-tiers). Read that table before picking
a connector for production. Anything not listed as GA has not been tested against
live infrastructure.

Delivery is **at-least-once** with sink-side idempotency for duplicate suppression.
Where this document says a guarantee is scoped or unfinished, that is the literal
state of the code, not modesty.

**Initial load is available for PostgreSQL, MySQL, MongoDB and Oracle (LogMiner), and
off by default.** Set `initial_load: "true"` on one of those CDC sources and the rows
already in the watched tables are carried across before streaming begins. How each
source pins the boundary between backfill and stream, and what that means for
duplicates, is in [Initial load](docs/initial-load.md).

---

## Enterprise Data Platform Features

Hermod is built for mission-critical enterprise data workloads, providing robust features for governance, reliability, and observability:

- **Two-Phase Commit (2PC) across a transactional sink group**: A group of sinks commits atomically — either every member applied the batch or none did — and the guarantee survives a crash, because the coordinator's decision is durable before any member is told about it. Recovery uses **presumed abort**, and a reaper rolls back anything left in doubt past a deadline, which is what keeps an interrupted round from holding PostgreSQL locks indefinitely. Scope, stated plainly: **the PostgreSQL (and YugabyteDB) sink and the MySQL (and MariaDB) sink can participate**, so a group can keep PostgreSQL and MySQL destinations consistent with each other; MySQL needs 5.7.7+ and MariaDB 10.5.2+. A group containing a sink that cannot take part is refused at construction rather than silently degraded. Kafka does *not* participate — it previously carried no-op stubs that would have reported a failed rollback as a success. See [Distributed transactions](docs/transactional-sink-groups.md#distributed-transactions-transactional-sink-groups), including the operational hazard note, before enabling.
- **SSO & OpenID Connect (OIDC)**: Support for centralized identity providers like **Okta**, **Auth0**, and **Azure AD** for platform-wide authentication and RBAC.
- **AI automation**: Prompt, extract, classify, embed and retrieve with Claude, ChatGPT, Gemini, DeepSeek, Ollama, Amazon Bedrock, Google Vertex AI or any OpenAI-compatible model; **saved AI connections** steps choose by name; a **data residency** rule per virtual host; an **AI Agent** node whose writes wait for human approval; a **Browser Robot** that works on websites with no API, by fixed steps or a goal, and asks before it submits ([browser robots](docs/browser-robots.md)); an **MCP server** so Claude and other MCP clients can run Hermod workflows; run history with replay; cost per run, estimates before a preview and an optional answer cache. See [AI automation](docs/ai-automation.md).
- **Data lineage & impact**: One graph of the tables, topics, files, endpoints and ML models each vhost's workflows read and write, built from their saved configuration. Pick a source to see every workflow and asset downstream of it — what breaks if it changes. Scoped to the vhosts you may see. See [Data lineage](docs/lineage.md).
- **hermod-agent for devices**: A small separate program for a Raspberry Pi, an industrial PC or a Windows PC that reads serial devices (RS-232, USB-serial, ESP32 and Arduino boards), devices on the LAN (TCP, UDP, Modbus TCP), Modbus RTU, USB HID scanners and ZKTeco attendance clocks, keeps every reading on its own disk, and deletes it only after the workflows reading it in Hermod have finished with it. It finds LAN devices over mDNS, connects over gRPC or, behind Cloudflare Tunnel or an HTTPS proxy, over `wss://`, and can update itself to the release Hermod runs. Agents are added per vhost with a revocable token; a workflow reads them with the **Agent** source and sends devices their saved commands with the **Agent device sink**. See [hermod-agent](docs/hermod-agent.md).
- **Email, push, WhatsApp and Telegram through panmail**: The Panmail sink sends each message through a panmail gateway as an **email**, an **FCM push notification** (to device tokens, a topic or a condition, with title, body, image and app data), an approved **WhatsApp template** (to one number or many, values filled in order, optional media header and buttons, direct or bulk) or a **Telegram message** through one of the gateway's bots (to one chat or many, text or a file with a caption, HTML or MarkdownV2, rows of link or callback buttons, silent or protected). Pick the channel at the top of the sink's form; a sink saved before channels existed stays email. Every field is a template over the row. Push, WhatsApp and Telegram sends always carry an idempotency key derived from the message, so a retry is answered with the first send rather than delivered twice. Alerts can go the same three ways: *Settings › Connectivity › Panmail* takes a push provider and topic or tokens, and a WhatsApp number, template (`{{1}}` the title, `{{2}}` the message) and numbers, beside the email settings.
- **Vector Database Sinks**: Built-in support for **Pinecone**, **Milvus**, and **pgvector** to power enterprise AI knowledge bases and RAG pipelines.
- **Hermod CLI (`hermodctl`)**: A powerful terminal-based tool for workflow linting, secret management, and real-time remote monitoring.
- **Global Schema Registry**: Enforce data contracts with built-in JSON Schema, Avro, and Protobuf support. Automatically tracks schema versions and ensures backward compatibility.
- **Workflow Versioning & Rollback**: Every change to a workflow is automatically versioned. One-click rollback allows you to quickly revert to a known stable configuration.
- **Distributed State & Coordination**: Native support for **Redis** and **Etcd** backends for consistent state management across multiple worker instances.
- **Redis Lookup and Redis Set**: A Redis Lookup step enriches a record from a key, and Redis Set, as a sink or as a step in the middle of a flow, writes one: `SET` of a value or `HSET` of one field or a whole object, with templated keys, an optional TTL and, for `SET`, only-if-absent. A key whose template has no value on the record is refused rather than written to one shared key, and a batch goes out in one `MULTI`. Both Redis sinks, Stream and Set, take a host, `host:port` or `redis://`/`rediss://` address with TLS, an ACL user and a database, and a failed connection says what to check, in Hermod and in redis.conf.
- **Short Link**: A step that shortens an address in each record on your own [short](https://github.com/gsoultan/short) server and adds the short address to the record, ready for an email, WhatsApp or push step after it. Retries and replays reuse the record's link, and previews make none.
- **Enterprise Secret Management**: Securely resolve credentials from **HashiCorp Vault**, **AWS Secrets Manager**, and **Azure Key Vault** using the `secret:key` prefix. A saved workflow holds no connection password: sources and sinks keep theirs encrypted in their own record, and a password or API key typed into a step is saved as a vhost secret the step refers to.
- **Role-Based Access Control (RBAC)**: Granular permissions for Administrators, Editors, Operators (Viewers who may also turn workflows on and off and replay runs and dead letters) and Viewers, including VHost-level isolation. Renaming a vhost carries its workflows, connectors, users, secrets and ML data to the new name. Moving a workflow to another vhost takes its connections along: the new vhost's identical connection is used (and the old one deleted if nothing else uses it), one another workflow still uses is copied, an unused one moves, and a CDC source other workflows read stays shared. Its secrets follow too: copied when the new vhost lacks them, left alone when it has them, and removed from the old vhost once nothing there reads them. Flow settings shows the plan before the save and takes a value for a secret neither vhost has. See [Moving a workflow to another vhost](docs/vhost-move.md).
- **Visual workflow editor**: A flow's read-only view and its editor share one layout, on a desktop and on a phone, where the flow is drawn top to bottom and the actions sit in a bottom bar. While a flow runs, both show it live: each step card carries its counts, errors, problems such as stuck or circuit open, and the newest record it passed on, and the lines move only while messages cross them. A scheduled flow is drawn run by run instead: a strip says the run is in progress and how far it is, the working step is highlighted with its timer, each step shows how long it took or why it failed, the lines a record crossed are marked, and between runs the strip counts down to the next one and can replay the last. The **Tuning** tab shows the engine's real throughput, error rate, backpressure (the fullest sink buffer) and latency, with a table per sink and per step, and says when the flow is off instead of showing zeros.
- **When a message fails**: Each workflow says how many times a message is tried, how long to wait between tries (each retry waits longer than the one before), and what happens after the last try: **park it** on the Dead Letters page and keep going (the default), **leave it on the source** to come back after a restart while later messages go through, or **pause the workflow**. A paused workflow writes nothing after the failed message, so a later change to the same row (a DELETE behind a failed UPDATE) cannot overtake it. The flow page shows the error and the message with **Retry now**, **Edit and retry** and **Skip it** (parks it in Dead Letters, after typing "skip"), and an alert goes out through the notification channels. Operators may answer a pause; it works whichever worker runs the flow. Dead letters replay oldest first, and a RabbitMQ stream source stores its offset only up to the last message every earlier one of which was acknowledged.
- **Errors in one place**: **Activity › Errors** lists every problem in every flow — messages failing at one step for one cause, counted, or a flow that stopped on an error — with the flow and step, how many messages and since when, Hermod's diagnosis and best fix, and links to the flow, a failed run and its dead letters. Home sums it up in one row with the top three problems, the Activity sidebar item carries how many need fixing, and an alert goes out through the configured channels once per problem (at most every 15 minutes) and again when it recovers. Both alerts can be switched off under Settings › Connectivity › Failure alerts.
- **Message Tracing & Visual Journey**: Visualize the exact path of a single message through the DAG, including latency and data mutations at each step. The trace list and the journey scroll independently, and on a phone they are shown one at a time at full width.
- **Pipeline Health Heatmaps**: Real-time visualization of throughput and error rates directly on the workflow canvas.
- **WebAssembly (WASM) Transformations**: Run custom business logic written in Go, Rust, or C++ at near-native speed within the pipeline.
- **Automated PII Scanning**: Built-in `mask` transformation detects and redacts sensitive data (PII/PHI) using a sophisticated regex-based discovery engine.
- **Field-Level Encryption**: `encrypt` and `decrypt` transformations seal named fields, so sensitive columns stay unreadable in the sink and are recovered only where a downstream pipeline is configured with the same key. Fourteen algorithms are selectable — AES-128/192/256 in GCM, CBC, CTR and CFB, plus ChaCha20-Poly1305 and XChaCha20-Poly1305 — with AES-256-GCM the default. Keys can be a hashed passphrase (the default), raw/hex/base64 bytes, or derived with PBKDF2 or scrypt, and the payload written as base64, base64url or hex. Each value gets a fresh random nonce, so an encrypted field cannot be used as a join key; in the default envelope format values are written as `enc:v1:…`/`enc:v2:…` and already-encrypted values are left alone, making a re-run idempotent. A `raw` format drops the envelope so a column encrypted by **another system** can be read and written — see [Decrypting data Hermod did not encrypt](docs/encryption.md#decrypting-data-hermod-did-not-encrypt). Decryption failures fail the message by default (`onError` can relax this to `skip` or `null`). The key is configured on the node, which means it is stored with the workflow definition.
- **Audit Logging**: Complete history of administrative changes and system events for security and compliance audits.
- **Dependent multi-table writes in one transaction**: The Transactional SQL sink runs an ordered list of `INSERT`, `UPDATE`, `DELETE` or `MERGE` statements against one database in a single transaction, and a later statement can use what an earlier one returned — an order's generated id in its lines, with `forEach` writing one line per list element. If any statement fails, nothing is written. It runs on PostgreSQL, YugabyteDB, MySQL, MariaDB, SQL Server, SQLite and Oracle, and on PostgreSQL, YugabyteDB, MySQL and MariaDB it can commit together with other databases through two-phase commit. Its form has a Guided mode that writes the SQL from tables and fields, and a Test button that runs everything against the database and rolls it back. See [Transactional SQL sink](docs/transactional-sql-sink.md).
- **At-least-once delivery with exactly-once *effects* at the sink**: Messages are acknowledged only after successful delivery, using the **Transactional Outbox** pattern for SQL sources. Combined with sink-side idempotency keys (see [Idempotency and Exactly-Once Effects](docs/reliability.md#idempotency-and-exactly-once-effects-sink-side)), a duplicate delivery does not produce a duplicate row. This is *not* end-to-end exactly-once delivery: the transport is at-least-once and duplicates are suppressed where they land, which is the same guarantee most of this category actually ships.
- **Sink chaining**: A sink can continue after its write. It then has a Written and a Failed output, any steps can follow it, and it passes on what the destination answered: a message or post id from the messaging sinks, the stored row from PostgreSQL and YugabyteDB, rows affected and the generated id from the other databases, the partition and offset or sequence from the queues, the status and body from HTTP, the record id from the SaaS sinks, and the path, key and etag from file and object stores. A send whose outcome is unknown is not retried, so it is not sent twice. A failure goes down the Failed output with its reason instead of to the dead-letter queue, and still counts toward alerts. Every sink can continue; one with nothing to report passes on when and how it was written. Test and Run preview show the answer (a write to PostgreSQL, YugabyteDB, MySQL, MariaDB, SQL Server, Oracle or SQLite runs and is rolled back) and can be run as failed. See [Continue after a sink's write](docs/workflows.md#continue-after-a-sinks-write).
- **Stateful Event Correlation (Join/Zip)**: Wait for and join messages from multiple sources based on a common key before downstream delivery.
- **Circuit Breaker & Failure Recovery**: Protect downstream systems with a built-in Circuit Breaker node. Automatically routes messages to failure branches when error thresholds are exceeded.
- **Interactive Workflow Debugger**: Real-time message pausing, stepping, and inspection directly from the UI. Pause messages at any node to inspect payload state and resume processing when ready.
- **Previews that do not write**: Simulate, Run Preview and the SQL builder's preview run Execute SQL, DB Lookup and SCD steps inside one database transaction that is rolled back when the preview ends, so pressing a button in the editor never changes a real table. Statements that would escape the rollback (`COMMIT`, several statements, DDL on databases that commit it implicitly) are refused in a preview, and on ClickHouse, which cannot roll back, a preview runs reads only. A preview also writes nothing to a sequential sink, records no approval and sets no Redis key, so a Viewer may simulate a saved workflow and open its steps' settings read only. See [Previews run in a rolled-back sandbox](docs/workflows.md#previews-run-in-a-rolled-back-sandbox).
- **Visual Lineage with Data Diffs**: Enhanced message tracing with "Before and After" snapshots for every transformation node in the DAG. Visually debug exactly how data is mutated at each step.
- **Performance recommendations**: A running flow's Tuning tab ranks what would make it faster or steadier, with the numbers behind each suggestion: the step that takes most of the time, a filter that should run before an expensive step, a sink that stays full, a step that is usually quick and sometimes very slow, a lookup with its cache off. Hermod never tunes a flow on its own. A change it can make is proposed for an editor to approve, saved as a new version that can be rolled back, and followed by a before and after comparison of step time and failures. The same tab checks each DB Lookup step's query on its PostgreSQL source without running it: which index it uses and of what type, or why it reads the whole table (a key wrapped in `TRIM(LOWER(...))`, a leading-wildcard `LIKE`, a hash index asked for a range), with the `CREATE INDEX CONCURRENTLY` statement to copy. When a DB Lookup runs out of time on a running flow, Hermod checks why at once (a slow query, a lock, or a database that does not answer), and the Runs tab, the message trace and the Dead Letters page lay out what it found: what happened, the evidence, and numbered steps to fix it, each proposed index with its own SQL to copy. When a step only had to wait its turn for a connection, the Runs tab names Hermod's own queries that held the database, checks each SQL step's plan the same way (without running it), and a waiting DB Lookup's own query too, and shows the indexes to add or conditions to rewrite when the plan finds any, with a link to edit that step, followed by what else would shorten the wait. The AI pass of the optimizer is **off by default**: left on, it would send a failing flow's status, payload samples included, to a language model every cycle.
- **Intelligent Data Quality Alerts**: Automated detection of data quality drift using the `governance.Scorer`. Alerts trigger when schema adherence or DQ scores drift from historical averages.
- **Global Mesh Governance (experimental)**: A cluster registry and an HTTP forwarding sink, letting one Hermod instance route messages to another. Scope check: it is roughly 320 lines, `Failover` marks a cluster's status and logs rather than redirecting traffic, and there are no health checks, retries or partition handling. Treat it as a foundation, not a control plane.
- **WASM & Blueprint Marketplace**: Discover, version, and share custom WebAssembly transformers and Go-based workflow blueprints via an integrated Marketplace.
- **Oracle CDC with LogMiner**: Set the Oracle source's change capture method to **LogMiner** and it reads inserts, updates and deletes from the redo logs, with before and after images, resuming from the last acknowledged SCN after a restart. It needs archive logging and supplemental logging; see [Oracle CDC](docs/oracle-cdc.md). The default method is still **incremental polling**, which tracks a monotonically increasing key and so sees **inserts only**. Query construction for polling goes through `sqlutil.BuildIncrementalQuery`, which applies each dialect's row limit *after* the sort (Oracle's `ROWNUM` is evaluated before `ORDER BY`, so it is applied to an ordered subquery — getting this wrong silently skips rows).
- **IBM DB2 source (no driver in this build)**: The DB2 source opens the `go_ibm_db` driver, which needs CGO and IBM's native client library. Release builds use `CGO_ENABLED=0` and include neither, so a DB2 source cannot connect.
- **Advanced Database Mapping & Schema Discovery**: Production-ready column mapping for all major databases (**Postgres**, **MySQL**, **MSSQL**, **Oracle**, **Snowflake**, **MongoDB**, etc.). Supports automatic table creation, identity/auto-increment columns, and "Smart Mapping" from both source and sink schemas.
- **Resource-Aware Sharding**: Advanced worker sharding using Rendezvous hashing weighted by real-time CPU/Memory metrics. Ensures optimal workload distribution and prevents workflow flapping with built-in hysteresis.
- **AI-Native Transformations**: Integrated "Cognitive ETL" nodes for **AI Enrichment** and **AI Mapping**, supporting OpenAI and local Ollama models. Includes **AI Mapping Suggestions** that automatically propose fixes for schema mismatches.
- **Auto-Parallelization & Node-Level Backpressure**: The engine automatically detects independent branches in your DAG and executes them in parallel. Built-in node-level backpressure ensures that slow sinks or transformations don't block healthy execution paths.
- **Adaptive Throughput Control**: The engine automatically monitors processing latency and throttles ingestion if downstream sinks are under pressure or if worker resources are constrained.
- **Self-Healing "Safe Mode" & Anomaly Detection**: Automatically detects processing anomalies (e.g., latency spikes) and can enter a "Safe Mode" during critical failures, keeping failed messages on the Dead Letters page to preserve data and maintain system stability.
- **Missing Changes Are Never Skipped**: When a source's change log moves on before Hermod reads it (SQL Server's CDC cleanup job, a purged MySQL binlog, a PostgreSQL slot invalidated by `max_slot_wal_keep_size`), the flow stops with the status *Changes missing* instead of skipping ahead or retrying forever. The flow page, Home and the alert channels say what is missing and why, and an Editor chooses: re-read the table and continue, or continue with the gap. A lost PostgreSQL slot is dropped and made again only after that choice. A failover counts too: a MySQL flow goes on by itself on the replica that took over when `gtid_mode = ON` (see [MySQL change capture](docs/mysql-cdc.md)), and without GTIDs it stops, because a binlog position means nothing on another server; likewise a persistent PostgreSQL slot that is missing on the new primary stops the flow instead of being quietly made again at the new server's WAL head (on PostgreSQL 17 and later Hermod creates its slots with `failover = true`, so with `sync_replication_slots` on the standby the slot survives the switch). The same holds for the other ways a change log can lose a flow's changes while it runs or is stopped: a slot dropped or invalidated while the flow is streaming, a table taken out of the publication, a flow on a shared slot stopped longer than the slot is held for it, and a crash in the middle of an initial load (the load runs again instead of being skipped). A replication stream that cannot be re-established, or that goes silent behind a network partition, is reconnected on its own and shown on the flow instead of looking like a quiet table. Each of these is proven by a real-failure test that writes known rows, causes the failure (killing Hermod with SIGKILL, dropping or invalidating the slot, partitioning or cutting the network, failing over, purging the binlog) and checks that every row arrives or the flow stops and says why (`pkg/comm/source/{postgres,mysql}/dataloss_integration_test.go`).
- **Bounded Run Recording**: Each flow records a share of its messages step by step for the Runs tab (1 in 100 by default, set under *Flow settings › Record runs step by step*), keeps them for its Trace Retention window, keeps logs for *Settings › Platform › Log Retention (Days)*, and keeps form submissions its flows have finished with, uploaded files included, for *Form Submission Retention (Days)* (30 by default). An hourly sweep deletes what is past each window, so Hermod's own database stays bounded.
- **Change Logs Nobody Reads**: Hermod watches every source database for whatever keeps change log for a reader — PostgreSQL replication slots, the SQL Server capture job and capture instances, MySQL/MariaDB binlog readers and retention — including ones made by other programs such as Debezium. A slot no one has read for an hour, or one holding more than 10 GB, shows on Home under *Needs you*, as a badge in Connections and on the source's **Diagnosis** tab, and is sent to your notification channels, with the command that fixes it. When a slot is read but PostgreSQL still keeps WAL because someone left a transaction open, the check names that transaction (its session, program, user and database, or the name of a forgotten prepared transaction) and how long it has been open, instead of blaming the flow. Where the log is not kept per reader, Hermod watches where each of its own flows reads on instead: a stopped MySQL, MongoDB or Oracle LogMiner flow is flagged once half of the log's reach is used up, with how long is left before its unread changes start to be deleted (Oracle does not say, so there it gives only the share used), so you can start it in time instead of re-reading the tables. Once the log has moved on past it, because a MongoDB oplog rolled over or archived Oracle redo was deleted before LogMiner read it, the flow stops with *Changes missing*, as above. On PostgreSQL 18 with `idle_replication_slot_timeout` set, an unread slot also says how long it has before PostgreSQL invalidates it. Hermod only reads: it never drops a slot or disables capture for you. Thresholds are under *Settings › Connectivity*. A check of PostgreSQL slots needs no extra grant; SQL Server's job state needs read access to `msdb`, and MongoDB's oplog needs read access to `local`. See [When a stopped flow is about to lose its place](docs/connectors.md#when-a-stopped-flow-is-about-to-lose-its-place).
- **Stall Detection & Automatic Recovery**: A wedged pipeline is detected and rebuilt without an operator. Two independent watchdogs cover the two ways a pipeline can wedge — work outstanding that never completes, and a CDC stream that stops being served (detected against the source's own `wal_sender_timeout` keepalive cadence; every standby update asks the server to reply, so a stream catching up through retained WAL is never mistaken for a dead one). Recovery is a supervised restart with an exponential backoff, jitter, and a bounded restart budget, so a genuinely broken sink escalates to a human instead of looping. Nothing is lost: un-acknowledged changes replay from the replication slot's confirmed position.
- **Oracle Archive Space Watch**: For an Oracle source that uses LogMiner, the same watch reads how full Oracle's recovery area is and whether every archive destination can still be written. It warns at 85% full and again at 97%, Oracle's own alert levels, not counting files Oracle can delete by itself, and says roughly when it fills at the last day's pace. A full area stops every change on the database, so Hermod also recognises Oracle refusing its login for that reason (`ORA-00257`). It needs `SELECT` on `V_$RECOVERY_FILE_DEST` and `V_$ARCHIVE_DEST`; see [Oracle CDC](docs/oracle-cdc.md#archive-space).
- **What Polling Can Miss**: MariaDB, YugabyteDB, DB2, Cassandra, ScyllaDB, SQLite, ClickHouse and Oracle without LogMiner have no change log reader: Hermod asks their tables for rows above the last ID. The source's form and its **Diagnosis** tab say what that misses: updates and deletes, rows whose transaction commits after one with a higher ID, rows already in the table with a lower ID than the first one read, and, when no ID field is set, everything after the first row.
- **Public forms**: A Form source serves a page at `/forms/<path>` built in the form builder (short and long text, email, phone, website, numbers, ratings, dates, choices (typed in, or loaded on the server from an API or a saved database connection), consent, repeating groups with calculated totals, signatures, image and file uploads, show-when rules and multi-step pages, with its own theme, colours, fonts and logo, previewed on desktop and phone), and each submission flows into its workflow; a Read File step turns an uploaded spreadsheet, CSV, JSON, XML, text or Word file into rows. The server checks every answer against the field's rules again, drops keys the form does not ask for, keeps numbers as numbers (as text when JavaScript would round them), judges uploads by their contents and size, and refuses SVG and HTML. Spam is kept out by a signed page token with a minimum fill-in time, an off-screen trap field, a per-visitor hourly limit and an optional Cloudflare Turnstile captcha; the page runs only Hermod's own script, under a strict Content-Security-Policy. A form can be shown on your own websites with a two-line snippet: it runs in a sandboxed frame on Hermod's origin, and browsers refuse to show it on any website you did not list. See [Forms](docs/forms.md).
- **Change Capture Pre-flight**: Test Connection on a PostgreSQL, MySQL/MariaDB or SQL Server source with change capture on also checks the database itself: `wal_level`, free replication slots and senders, the role's `REPLICATION` right and each table's replica identity on PostgreSQL; `log_bin`, `binlog_format`, `binlog_row_image`, binlog grants and binlog retention on MySQL; database and table CDC, the SQL Server Agent and uncaptured new columns on SQL Server. Every problem comes with the command that fixes it. A red check blocks saving the source with change capture on; it can still be saved as polling. The checks are read-only and change nothing on the database (`POST /api/sources/preflight`).
- **Generic Protobuf Source**: A universal source that can dynamically load `.proto` files at runtime, providing type-safe ingestion for any Protobuf-based service without recompilation.
- **Stateful Windowing**: Support for **Tumbling**, **Sliding**, and **Session** windows in aggregation nodes, enabling complex real-time analytics and time-series processing directly in the pipeline.
- **Hot-Reloading for Scripts**: Transformation logic in **WASM** or **Lua** can be updated on-the-fly. The engine detects changes and reloads the logic without requiring a workflow restart.
- **OpenTelemetry (OTLP) Native**: Built-in support for exporting internal traces and metrics to standard enterprise observability stacks via the OTLP protocol.
- **Enterprise Connectivity**: Native, optimized connectors for high-scale enterprise sinks like **Snowflake**.

---

Hermod works by reading data from a `Source`, buffering it in a high-performance buffer (in-memory `RingBuffer` or persistent `FileBuffer`), and then writing it to a `Sink`. This architecture allows it to handle peak loads and provide a flexible way to connect different databases to various message streams.

```
[Source] -> [Buffer] -> [Sink]
   ^           |          ^
   |        [Engine]      |
   +-----------+----------+
```

## Install

On a Linux server, as a service that starts on boot:

```bash
curl -fsSL https://raw.githubusercontent.com/gsoultan/hermod/main/deploy/package/install.sh | sudo sh
```

Or as a container:

```bash
docker pull ghcr.io/gsoultan/hermod:1.23.0
```

A Helm chart, Linux packages, building from source and `go get` are covered in
[Installing Hermod](docs/install.md). See [CHANGELOG.md](CHANGELOG.md) for what changed
in each release.

To read serial and LAN devices on another machine, install `hermod-agent` there. It runs as
a service on Windows, Linux and macOS workstations, edge servers and the Raspberry Pi; each
release attaches a build per platform. See [hermod-agent](docs/hermod-agent.md#platforms).

---

## Development Quick Start

```bash
./scripts/dev.sh
```

That brings up Postgres, the API, a worker and the UI, and completes first-run setup.
Open **http://localhost:5175** and sign in with **`admin` / `admin`**. The options, the
ports, and managing the database container are in
[Developing Hermod](docs/development.md#running-hermod-locally).

## Documentation

The README is the overview. Each topic has its own page under [`docs/`](docs/):

- [Installing Hermod](docs/install.md): A Linux server in one command, the container image, the Helm chart, packages, building from source, and `go get`.
- [Updating Hermod](docs/updating.md): Checking for releases, automatic or manual updates (also for `.deb` installs), and how an install is verified and rolled back.
- [Connectors](docs/connectors.md): Which connectors are production-ready, the evidence behind each tier, and every connector `type` the factory can build.
- [Using Hermod](docs/usage.md): The command-line client, embedding Hermod as a Go library, running the API and workers, supported platforms, and the admin settings endpoints.
- [Workflows](docs/workflows.md): Control flow, fan-out, versioning and rollback, workflows as MCP tools, blueprints, and the advanced transformation nodes.
- [Environments](docs/environments.md): Linking a staging install to production and promoting workflows between them, with approval and rollback.
- [Reliability and delivery guarantees](docs/reliability.md): What Hermod does to avoid losing data, the delivery guarantee it makes, and sink-side idempotency.
- [Distributed transactions](docs/transactional-sink-groups.md): Transactional sink groups: committing one batch to several sinks atomically.
- [Transactional SQL sink](docs/transactional-sql-sink.md): Writing one message to several tables of one database in one transaction, where a later statement uses an id an earlier one returned.
- [Initial load](docs/initial-load.md): Carrying the rows already in a table across before streaming starts.
- [PostgreSQL CDC](docs/postgres-cdc.md): Replication slots and publications.
- [MySQL change capture](docs/mysql-cdc.md): Failover to a replica by GTID.
- [API sources and streams](docs/api-sources.md): GraphQL, webhook and gRPC sources, synchronous responses, and the real-time SSE stream.
- [Schema registry and data governance](docs/schema-registry.md): Schema validation and Confluent Schema Registry interop.
- [Security](docs/security.md): Authentication, two-factor sign-in, audit logging, security headers and CORS.
- [Encryption](docs/encryption.md): Credential encryption, master key rotation, and the field-level encrypt and decrypt transformations.
- [Observability](docs/observability.md): Metrics, tracing, alerting, schema evolution, rebalancing, and the health and readiness probes.
- [Deploying and running Hermod](docs/deployment.md): Production settings, Kubernetes, worker coordination, backup and shutdown.
- [Performance tuning](docs/performance.md): Tuning guide, the Postgres bulk-load fast path, and benchmarks.
- [Developing Hermod](docs/development.md): The local dev stack, running the integration and UI tests, and what CI runs.
- [Data lineage and impact](docs/lineage.md): The lineage graph and the downstream impact of changing a source.
- [Oracle CDC with LogMiner](docs/oracle-cdc.md): Setting up log-based change capture from Oracle.
- [AI automation](docs/ai-automation.md): The language-model nodes, the agent, retrieval, the MCP server and the workflow builder.
- [Machine learning](docs/ml.md): Training models on your data, connecting models served by mimir-server, KServe, Triton, MLServer or MLflow, and calling them from workflows, REST and gRPC.
- [Expression functions](docs/expression-functions.md): The functions you can call in expressions, conditions and templates.
- [hermod-agent](docs/hermod-agent.md): The agent that reads serial, LAN, Modbus and HID devices next to the hardware, adding agents and claiming devices, the Agent source, commands through the Agent device sink, discovery and self-update.
- [ZKTeco attendance clocks](docs/zkteco.md): Punches from ZKTeco clocks as JSON, read by hermod-agent over port 4370 or pushed by the clocks over ADMS; no biometric data is read.
- [Structural nodes](docs/structural-nodes.md): Nodes that reshape a record, parse text inside it, read an uploaded file (Excel, OpenDocument, CSV, TSV, JSON, XML, text or Word) into rows, enrich it from a file, or do geometry on it.

Also at the top level: [BENCHMARKS.md](BENCHMARKS.md), [RUNBOOK.md](RUNBOOK.md),
[ROADMAP.md](ROADMAP.md) and [CHANGELOG.md](CHANGELOG.md).

## Roadmap

For a detailed view of planned features and future development ideas, please refer to the [ROADMAP.md](ROADMAP.md) file.

## Contributing & Documentation

- Always update the documentation when you add a new feature or change user‑visible behavior: the
  page under `docs/` that covers the topic, and the feature list in `README.md` if the feature is new.
  - Include a brief description, how to enable/use it, and any relevant config flags, env vars, API endpoints, or UI locations.
  - If the UI is affected, verify the UI builds (`cd ui && bun run build`) or run the quick verify script on Windows: `pwsh -File scripts/quick-verify.ps1`.
  - Keep examples up to date. Add to the page that covers the topic; a new page is for a new topic,
    and gets a line in the [Documentation](#documentation) list.
- When a change alters how a part of Hermod works, update the matching note in
  `.serena/memories/` and its line in `.serena/memories/core.md`, the index, so the next
  reader starts from the current design rather than the one before it.

## License

Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved. Hermod is proprietary software
under the [Hermod Proprietary License](LICENSE). The same notice, with the running version, is on
the **About Hermod** page of the web UI (Settings → About Hermod, or the account menu).

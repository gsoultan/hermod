# Workflows

Control flow, fan-out, versioning and rollback, workflows as MCP tools, blueprints, and the advanced transformation nodes.

## Advanced Logic & Control Flow

Hermod provides a suite of advanced nodes for complex data orchestration:

- **Switch Node**: Branching logic based on message content. Supports multiple cases and a default path.
- **Foreach Node (Fan-out)**: Splits a single message into multiple independent messages based on an array field. Adds `_fanout_group`, `_fanout_index`, and `_fanout_total` metadata.
- **Collect Node (Fan-in)**: Synchronizes parallel branches from a `Foreach` node. Waits for all items in a group to arrive before emitting a single merged message.
- **Deduplicate Node**: High-speed, in-memory deduplication using rotating Bloom filters. Prevents processing of duplicate messages within a rolling window.
- **Wait Node**: Pauses execution for a specified duration (e.g., `10s`, `1h`). Durations > 30s are automatically suspended to the database for reliability.
- **Approval Node (HITL)**: Halts the workflow and creates a manual approval request. Supports custom form definitions (JSON) that users fill out in the Approvals UI.
- **Log Node**: Explicitly sends data or fields to the live logging system, helpful for debugging production workflows.
- **Error Branching**: All nodes support an `error` output branch. If a node fails, the engine automatically routes the message along the `error` edge if configured.
- **Splitting and merging lines**: a node may feed several nodes (one line split into many) and several nodes may feed one (many lines merged into one). A node that several lines lead into runs once, after every line into it has either delivered or been ruled out by a branch that was not taken. When more than one line delivers, what each brought is merged into one message before the node runs (nested objects key by key; the node's `strategy` setting can ask for `overwrite` or `if_missing` instead), so a line split in two and drawn back together loses neither half. Simulate merges the same way, with the same rule (`traversal.MergeData`).

## Continue after a sink's write

A sink is normally the end of its branch: the record is handed to the engine's sink
writers, which deliver it in the background. Turn on **Continue after this write** on a
sink node and the node writes the record itself, then passes it on. Any steps can
follow, in sequence or in parallel: transforms, another sink, anything. They run only
once the write has finished.

The switch is offered on every sink. The ones in the table below pass on what the
destination answered; the rest (SSE, WebSocket, stdout and the like) pass on the common
fields only. A node that already continues keeps the switch, so it can be turned off. Turning it off when steps follow the sink asks first, then removes those
connections.

**Two outputs.**

- **Written** (`success`): the write landed. The record carries on with the sink's
  answer under the node's answer field.
- **Failed** (`error`): every retry failed or the destination refused the record. The
  record carries on with the failure under the same field: `error` (the error text,
  with any URL cut to scheme and host so a token in it is not shown), `error_code`
  (`refused`, `busy`, `timeout`, `unknown` or `failed`) and `attempts`. The message is
  acknowledged, it is not dead-lettered, and the failure still counts toward the
  workflow's error rate, alerts and the sink's circuit breaker. Left unconnected, a
  failure goes to the dead-letter queue as before.

**The answer.** The field is named on the node (**Pass on the answer as**). Blank uses
the sink's default, by kind: `sent` for a sink that sends a message, `row` for a
database, `published` for a queue or stream, `response` for HTTP, `record` for a SaaS
application and `stored` for a file or object store.

| Sink | Fields under the answer field |
| --- | --- |
| panmail email | `message_id`, `status` |
| panmail push (FCM) | `message_id`, `deliveries` |
| panmail WhatsApp | `message_id`, `status`, `deliveries` |
| panmail Telegram | `message_id`, `deliveries` |
| Telegram bot | `message_id`, `chat_id`, `thread_id`, `date` |
| Slack | `ts`, `channel` |
| Discord | `message_id`, `channel_id` |
| SMTP | `recipients`, `duplicate` (true when idempotency suppressed a resend) |
| FCM | `message_id`, `count` |
| Twitter, Facebook, LinkedIn | `post_id` |
| Instagram | `media_id` |
| TikTok | `publish_id` |
| PostgreSQL, YugabyteDB | the stored row, as `INSERT ... RETURNING *` gives it: generated ids and defaults included |
| MySQL, MariaDB, SQLite | `rows_affected`, `last_insert_id` |
| SQL Server, Oracle, Snowflake, pgvector, ClickHouse | `rows_affected` |
| Cassandra | `applied`, `statements` (how many the batch held) |
| MongoDB | `id`, `matched`, `modified`, `upserted`, `deleted` |
| Elasticsearch | `id`, `index`, `version`, `result` |
| Pinecone | `id`, `upserted` |
| Milvus | `inserted`, `id` |
| Kafka | `topic`, `partition`, `offset` |
| NATS JetStream | `stream`, `sequence`, `duplicate` |
| Pulsar, Google Pub/Sub | `message_id` |
| Kinesis | `shard_id`, `sequence_number` |
| RabbitMQ queue | `confirmed`, `routing_key` |
| MQTT | `topic`, `qos`, `message_id` (QoS 1 or 2 only: QoS 0 has no acknowledgement) |
| Redis stream | `stream`, `id`, `duplicate` (true when the record's id was seen before, so nothing was added) |
| Redis key | `key` (when one key was written), `written` |
| HTTP | `status_code`, `body` (decoded when JSON, read up to 64 KB) |
| Salesforce | `id`, `created`, `status_code` |
| ServiceNow | `sys_id`, `number` |
| Dynamics 365 | `id`, `status_code` |
| Google Sheets (append) | `updated_range`, `updated_rows` |
| File, FTP | `path`, `size` |
| S3 | `bucket`, `key`, `etag`, `size`, `version_id` |
| S3 Parquet | `bucket`, `key`, `etag` |

Every answer also has `written_at` (RFC 3339, UTC), `attempts` and `duration_ms`; a sink
not in the table answers with those alone. Long lists keep their first 100 items plus a
`<key>_count`, and text is cut at 4 KB, so an answer cannot grow a record without bound.
The editor offers these fields to every step after the sink. A sink reads the
destination's reply for an answer only when a step follows it: an unchained write costs
nothing new.

**Retries.** The write uses the sink's own retry settings (or the workflow's), waits out
a busy sink, does not retry a refusal, and goes through the sink's circuit breaker, as a
background write does.

**Sending at most once.** A message sent to a destination that never answered may or may
not have arrived. Retrying it could send it twice, so the Telegram bot, Slack webhook and
Discord webhook sinks do not retry: the record goes down the Failed output with
`error_code` `unknown`. Discord's bot API carries a nonce derived from the message id, so
a retry is recognised. Slack's bot API tags each post with the message's key; after an
unanswered post, the retry first looks for the tagged post in the channel and answers
with it if it arrived, and gives `unknown` only if it cannot tell.
The panmail sink keeps its duplicate guard after an unanswered send for the same reason,
but a send the panmail client refuses before sending it (a body or recipient that renders
empty, for example) left nothing behind: the guard is released and the record goes down
the Failed output with `error_code` `refused`.

**Test and preview.** A preview keeps nothing. A PostgreSQL, YugabyteDB, MySQL, MariaDB,
SQL Server, Oracle or SQLite sink runs the real write in a transaction that is rolled back,
and passes on what the database reported (PostgreSQL and YugabyteDB: the row it would
have stored). MySQL and Oracle commit DDL at once, so their preview writes into the table
as it stands and creates or alters none; on the others a table the write creates is
rolled back with it. Every other sink passes on sample values for its fields, marked
`preview: true`, and makes no outside call. **Run preview** in the sink's settings runs
it from there. Turn on **Test as failed** in the Test input to see the Failed output
instead; it applies to that one run. A walk outside the engine (a resumed approval or
wait, a dead-letter replay, Run now) retries a continuing sink's write with the
workflow's retry settings, and follows the output the write takes.

**Saving.** A connection out of a sink that does not continue is reported as a warning
when the workflow is saved. At run time such a connection is still followed as it was
before this feature, so existing workflows keep working.

## Execution‑Level Fan‑out (Foreach Node)

Hermod supports an execution‑level Foreach node that splits a single message into multiple independent messages based on an array path in the message data.

- Configure in UI: Add a node of type `Foreach` and set the required "Array Path" (e.g., `items`, `data.rows`).
- Runtime semantics:
  - For each element in the array, the engine emits a new message downstream.
  - Each emitted message includes helper fields in `data`:
    - `_item`: the current array element
    - `_index`: the 0‑based index
  - And correlation metadata for observability/idempotency:
    - `_fanout_group`: original message ID
    - `_fanout_index`: current index (string)
    - `_fanout_total`: total number of items (string)
- Error handling: If the node fails (e.g., path missing or not an array), the engine routes the message along edges labeled `error` from the Foreach node.

Notes:
- This Foreach node is different from the legacy data‑level "foreach transformer" which materializes arrays inside a single message. The execution‑level node produces N downstream executions.

Default is 15000 ms. WAL mode and other safe pragmas are enabled by default.

## Sub-flows

A **sub-flow** is a workflow you reuse inside other workflows: a shared address clean-up, a
validation, a write-and-audit. It starts at a **Sub-flow input** step instead of a source and ends
at one or more **Return** steps. Another workflow runs it with a **Run sub-flow** step.

- **Inputs.** The Sub-flow input step lists the fields the sub-flow takes, each optionally
  required. The Run sub-flow step maps the caller's fields onto them (`customer.zip → zip`). The
  sub-flow sees only those inputs, not the rest of the caller's record.
- **Outputs.** The Run sub-flow step maps fields of the result back into the caller's record
  (`normalized → customer.address`). With no outputs, the whole result is added under `subflow`.
- **Returns.** With more than one Return step, each named one (`valid`, `needs_review`) is its own
  way out of the Run sub-flow step. Every Run sub-flow step also has an `error` way out, taken by a
  failure inside the sub-flow that the sub-flow does not handle itself, with the caller's record as
  it was before the call.
- **Versions.** A Run sub-flow step pins a saved version of the sub-flow (creating it makes version
  1 and every save after makes the next), so changing the sub-flow never changes a caller until the
  caller picks the new version. The step lists the steps of the version it pins and says when a
  newer one is saved. "Latest saved" follows the sub-flow instead, and is picked up the next time
  the caller starts. A save of the sub-flow that would stop a caller on "Latest saved" from starting
  (an input it does not map, a return it branches on that is gone) is refused, naming the caller.
- **Used by.** The Sub-flow input step lists every workflow in the virtual host that runs the
  sub-flow, and the version each runs (`GET /api/workflows/{id}/callers`).
- **Turn selection into sub-flow.** Select steps on the canvas and choose **Turn N steps into a
  sub-flow**. They move into a new sub-flow, saved as version 1, and a Run sub-flow step pinned to
  it takes their place, wired as they were: each distinct way out becomes a Return, and an error
  edge becomes the step's `error` way out. You list the fields the steps read (its inputs) and the
  fields copied back (its outputs); the sub-flow sees nothing else, so list every field it needs.
- **How it runs.** When the caller starts, the pinned version's steps are spliced into the caller in
  place of the Run sub-flow step. A sub-flow therefore runs on the caller's worker, in the caller's
  run, with no network hop, and the source record is acknowledged only once every sink inside and
  outside the sub-flow has written. Run history lists the steps inside a sub-flow under the Run
  sub-flow step, with IDs such as `call~normalize`.
- **Delivery guarantees.** Everything checked about a workflow is checked with its sub-flows spliced
  in: commit together, the Kafka exactly-once rule, cycles. A sink inside a sub-flow writes with the
  caller's idempotency key plus the Run sub-flow step's ID, so the same sub-flow called twice writes
  two rows and a redelivery overwrites the rows it wrote the first time.
- **Limits.** A sub-flow cannot have a source, cannot be turned on by itself, cannot call itself
  (directly or through another sub-flow), and sub-flows nest at most five deep. A sub-flow must be
  in the same virtual host as its caller.

## Workflow Versioning & Rollback

Every time you save a workflow, Hermod automatically creates an immutable version in the database. This provides a complete audit trail and enables safe, rapid recovery:

- **Immutable History**: View all previous versions of a workflow, including the author, timestamp, and a summary of changes.
- **One-Click Rollback**: Instantly revert a production workflow to any previous stable version via the **History** tab in the Workflow Detail page.
- **GitOps Readiness**: Versioning ensures that workflow configurations can be managed as code and safely promoted across environments.

### Self-healing proposals

The optimizer's self-correction gate never changes a workflow on its own. When a node keeps
failing, it stores a **proposal**: a small patch with the value each field has now and the value it
would get (today, more retries with a longer interval on the workflow's `max_retries` /
`retry_interval`, capped at 10 retries and 10s).

- `GET /api/workflows/{id}/proposals` lists them, newest first (Viewer and up).
- `POST /api/workflows/{id}/proposals/{pid}/approve` applies one through the normal update
  path: it is validated, saved as a new workflow version and can be rolled back from the
  **History** tab. If the workflow has changed since the proposal was made, it is refused with
  `409` and marked `stale` (Editor and up).
- `POST /api/workflows/{id}/proposals/{pid}/reject` closes it without changing anything.

AI mapping suggestions for nodes that keep failing validation are **off** unless
`HERMOD_SELF_HEALING_AI_PROVIDER` is set, with `HERMOD_SELF_HEALING_AI_MODEL`,
`HERMOD_SELF_HEALING_AI_BASE_URL` and `HERMOD_SELF_HEALING_AI_API_KEY`, or `HERMOD_SELF_HEALING_AI_CONNECTION` names one of the
workflow's vhost's [saved AI connections](ai-automation.md#saved-ai-connections). The key must be a
`{{secret.NAME}}` reference, which is resolved for the failing workflow's vhost. Every string
in the sample is PII-masked before it is sent.

### Performance recommendations

A running workflow's **Tuning** tab has a Recommendations section: what would make the workflow
faster or steadier, most urgent first, each with the numbers it was drawn from.

Hermod reads every running workflow once every 30 seconds and keeps the last two hours of those
readings in memory. A reading holds counters and timings only (runs, failures and run times per
step, sink buffer fill and breaker state, lag), never message contents. The window starts again
when the workflow's engine restarts, and is gone when the server restarts. Recommendations that
compare readings over time appear after about two minutes and 100 messages.

| Recommendation | When it appears |
| --- | --- |
| Slowest step | One step takes 40% or more of the time all steps spend on messages |
| Run a filter earlier | A step drops half or more of its messages after a slower step has already processed them |
| Sink is backed up | A sink's buffer is 80% full or more in half of the readings |
| Sink breaker keeps opening | A sink's circuit breaker opened during the window |
| Step keeps failing | 5% or more of a step's runs failed |
| Messages are being dead-lettered | Dead letters grew during the window |
| Step is stuck | A step has had work in flight for 60 seconds without finishing any |
| Source is falling behind | Lag is above 10,000 and still growing |
| Step is sometimes very slow | 95% of a step's runs finish within a time at least 8 times its median, and at least 100 ms |
| Lookup cache is off | A DB or API lookup has `ttl` set to `0` |
| Runs are not being recorded | Record runs step by step is Off in Flow settings |

Run times are counted in doubling buckets, so "95% of runs finish within" is an upper bound
accurate to a factor of two.

- `GET /api/workflows/{id}/insights` returns the report (anyone with access to the workflow's vhost).
- `POST /api/workflows/{id}/proposals` with `{"rule": "...", "node_id": "..."}` turns a
  recommendation Hermod can apply into a pending proposal (Editor and up). Today that is
  `lookup_cache_off` (sets `ttl` to `5m`) and `trace_sampling` (sets the rate to 1%). The
  request names the recommendation only; the server decides the change, and answers `409` if the
  workflow no longer has that problem.

Hermod never tunes a workflow on its own. A proposed fix is approved, versioned and rolled back
exactly like a self-healing proposal. After approval the proposal shows step time per message,
failures and throughput before the fix and since, once the workflow has run long enough to
compare. Only the newest applied fix is measured.

A sink's batch size is recommended but never proposed: it belongs to the sink connection, which
other workflows may share.

#### Explaining the recommendations with AI

An explanation in plain words is **off** unless `HERMOD_ADVISOR_AI_PROVIDER` is set, with
`HERMOD_ADVISOR_AI_MODEL`, `HERMOD_ADVISOR_AI_BASE_URL` and `HERMOD_ADVISOR_AI_API_KEY`, or `HERMOD_ADVISOR_AI_CONNECTION` names a saved AI connection of the
workflow's vhost. The key
must be a `{{secret("NAME")}}` reference, which is resolved for the workflow's vhost; a plaintext
key is refused and the feature stays off.

When it is on, editors see an "Explain in plain words" button above the recommendations
(`POST /api/workflows/{id}/insights/explain`, Editor and up). One press makes one model call.

- What is sent: the window's length and message count, and each recommendation's title, text and
  numbers, up to 8 KB. Step names are in that text. Message contents are never sent; the advisor
  does not hold them.
- What it can do: return text. It cannot change a workflow or create a proposal, and the page says
  which model wrote it.
- What it costs: each call is checked against and counted in the vhost's and the workflow's
  [AI budget](ai-automation.md), and answers `429` when the budget is spent. The answer is capped
  at 600 tokens. Each call is written to the audit log as `AI_EXPLAIN_INSIGHTS`.

#### What Hermod did about each database, and what needs you

The Tuning tab's **Databases** section lists each PostgreSQL database the flow reaches (its source
nodes, and the sources its DB Lookup and Execute SQL steps query), from
`GET /api/workflows/{id}/insights/databases`. It reads what Hermod tracks in memory, refreshes
every 10 seconds and connects to nothing, so anyone who can see the workflow can read it.

Each database has two columns:

- **Fixed by Hermod**: what Hermod already did by itself. When a test query waits for a
  connection, Hermod learns how many connections it really gets there, through PgBouncer or not,
  and keeps a quarter of them free for lookups (see [PostgreSQL CDC](postgres-cdc.md)). When the
  database had no connection free in the last hour, it says that lookups were kept moving.
- **Needs you**: only what Hermod cannot change itself, each saying what Hermod already does
  about it. A long query (5 minutes or more) of this flow names its step and points to the SQL
  builder's Speed check. Other flows' long queries on the same database are named. When the
  database gives Hermod fewer connections than it is set to use, it says to raise PgBouncer's
  `pool_size` or the role's connection limit, and that until then Hermod runs safely, only slower.

#### Checking a DB Lookup's query and indexes

The Tuning tab's **Lookup queries and indexes** section checks each DB Lookup step's query on
its source when an editor presses **Check lookup queries**
(`POST /api/workflows/{id}/insights/lookup-plans`, Editor and up, written to the audit log as
`LOOKUP_PLAN_CHECK`). It works whether or not the workflow is running. For each step it shows:

- the statement the step sends, with `$1`, `$2` where message values go;
- each table the plan reads, and how: through which index and of what type (btree, hash, GIN,
  ...), or by reading the whole table;
- what to change, with the SQL to do it. Hermod never runs that SQL. It is
  `CREATE INDEX CONCURRENTLY`, which builds the index without blocking writes but reads the whole
  table, so run it in a quiet hour and outside a transaction.

What it flags, on a table of 10,000 rows or more (a smaller one is read whole as fast):

| Seen in the plan | What it proposes |
|---|---|
| A function around the key, such as `TRIM(LOWER(col)) = ...` in a filter or a join. An index on `col` cannot serve it. | Compare the plain column (clean the values when they are written), or an index on the expression exactly as the query writes it. |
| `LIKE '%...'` or any `ILIKE` | A trigram GIN index (`pg_trgm`). |
| `jsonb @>`, `?`, `?|`, `?&` | A GIN index (`jsonb_path_ops` for `@>`). |
| A range (`<`, `>=`, ...) on a column whose only index is a hash index | A btree index. A hash index answers equality only. |
| Equality and range conditions no index serves | One btree index, equality columns first and range columns last. |
| An index that fits, which the planner still did not use | Nothing to create. It expects too many rows to match; if the value is rare, run `ANALYZE` on the table. |
| `date_trunc('day', col) = value` where `col` has an index | No index. The range `col >= value AND col < value + interval '1 day'`, which selects the same rows and uses the existing index. For a message value the upper bound is cast to the column's type, because a parameter added to an interval would otherwise be taken for an interval. |

How the check reaches the database: the query is prepared and planned with
`EXPLAIN (VERBOSE) EXECUTE` under `plan_cache_mode = force_generic_plan`, in a `READ ONLY`
transaction with a 5 second `statement_timeout`. The transaction is rolled back and the prepared
statement is dropped afterwards. The query is never executed, and a query with two statements is
refused by the server. It works through PgBouncer in transaction mode, with or without
`max_prepared_statements`. Each step's check is limited to 15 seconds, and four steps are checked
at a time.

Limits:

- PostgreSQL sources only, for now. Any other source says so.
- The plan is the *generic* one, made without the message's values, because a check has no
  message. A running lookup may get a plan made for its actual values, which can differ when
  values are very unevenly spread.

#### Checking a query's speed while writing it

The SQL builder of DB Lookup, Execute SQL and Batch SQL has a **Speed** tab and a **Check speed**
button in its toolbar (`POST /api/sources/query/speed-check`, Editor and up, written to the
audit log as `SQL_SPEED_CHECK`). It plans the statement in the editor exactly as the check above
plans a lookup: `{{.path}}` templates become bound parameters, nothing is executed, and a write
statement is safe to check because the transaction is read-only and rolled back. It shows the
same findings, and the planner's estimated cost of the statement.

When a finding comes with a rewrite (today, a `date_trunc` equality), the builder also shows the
whole statement rewritten in its own terms, templates included, with **Apply to the query** and
**Copy**. The rewrite is planned before it is offered, so one the database refuses is never
shown, and the page says how many times less work the planner estimates for it. The cost is the
planner's estimate in its own units, not a duration: the page never shows a time it did not
measure. **Undo** under the editor puts the original statement back.

The check runs by itself once the statement has stayed the same for about a second, so the
advice is there before anyone asks for it. When it has something to suggest, the tab reads
**Speed (n)** and a line under the editor says *n ways to make this faster* with **Show**; when it
has nothing, nothing is shown. A check that ran by itself and failed (a statement half written
does not plan) stays out of the way; **Check speed** shows why. On PostgreSQL each automatic
check is planned and audited like a clicked one.

Besides the plan, the statement's text is read for what costs the database work it need not do
(`internal/advisor/querytext`), on every database:

| Rule | Fires on | Advice |
| :--- | :--- | :--- |
| `select_star` | `*` or `t.*` in the outermost select list | Name only the columns the flow needs |
| `write_without_where` | `UPDATE`/`DELETE` with no `WHERE` (or `LIMIT`) | It changes the whole table once per message |
| `not_in_subquery` | `NOT IN (SELECT …)` | Use `NOT EXISTS`; offered as a rewrite |
| `order_by_random` | `ORDER BY random()`, `RAND()`, `NEWID()` | Narrow first, or pick by key |
| `offset_paging` | `OFFSET` of 1000 or more, or taken from the message | Page by key |
| `union_distinct` | `UNION` without `ALL` | `UNION ALL` when duplicates cannot occur |
| `leading_wildcard`, `function_on_column` | `LIKE '%…'`, `LOWER(col) = …`, `YEAR(col) = …` | Only where no plan is read: on PostgreSQL the plan decides, knowing the table's size and indexes |

`x NOT IN (SELECT y FROM t [WHERE c])` is rewritten as
`NOT EXISTS (SELECT 1 FROM t WHERE t.y = x [AND (c)])` when x is a message value or a qualified
column, y a column, and the subquery one table with at most a `WHERE`. The two differ only when
the subquery returns a NULL (NOT IN then returns no rows), and the page says so. On PostgreSQL 16,
with the subquery's rows past `work_mem`, NOT IN planned at a cost of 53.5 million and the
rewrite at 5,784, returning the same rows.

On a database other than PostgreSQL only the text is read; the tab says index advice needs a
PostgreSQL plan, and nothing reaches the database, so nothing is audited.

## Recording runs, and what it costs in storage

**Flow settings** in the editor's menu decides how much of a flow's traffic Hermod keeps for the
**Runs** tab, and for how long:

- **Record runs step by step**: the share of messages recorded with every step's data. Off, 1, 5,
  10 or 25 in 100, or every message. A new flow records 1 in 100. Recording is decided per message,
  so a recorded message has all its steps. Manual runs are always recorded.
- **Trace Retention**: how long recorded runs are kept (1 day to 90 days, or indefinitely).
- **Audit Log Retention**: how long the audit log is kept. The audit log is shared by the whole
  deployment, so it is kept for the longest window any flow asks for.

Recorded runs are the largest thing Hermod writes to its own database: one row per step, each with
its payload (compressed, and stored once per message when steps do not change it). Storage grows
with messages per second × share recorded × steps × retention. Recording every message of a busy flow
for a week can take tens of gigabytes; 1 in 100 takes a hundredth of that.

Logs are kept for **Settings › Platform › Log Retention (Days)** (30 by default; 0 keeps them
forever). The hourly sweep deletes what is past each window.

## Workflows as MCP tools

Hermod serves the [Model Context Protocol](https://modelcontextprotocol.io) at `POST /api/mcp`
(Streamable HTTP, stateless), so an MCP client such as Claude or an IDE agent can use your
workflows as tools:

| Tool | What it does | Roles |
| --- | --- | --- |
| `list_workflows` | The exposed workflows you may see, with whether each can be run and whether it replies | any |
| `get_workflow_status` | Active flag, status, processed / error / lag counters | any |
| `run_workflow` | Sends `input` to the workflow's webhook source; a source in `response_mode: sync` answers with the workflow's result (`status`, `error`, `record`) | Editor, Administrator |

- **Opt-in per workflow.** Only workflows tagged `mcp` are offered. Others, and workflows in a
  vhost you cannot access, answer "not found".
- **Same authentication as the API.** Send a Hermod session token as `Authorization: Bearer ...`.
  There is no separate MCP credential and no anonymous access. The webhook's own API key and
  signature are not asked for: the caller is already an authenticated user.
- **Audited.** Every run is written to the audit log (`MCP_RUN_WORKFLOW`) and to the webhook
  request log, where it can be replayed.

## Workflow Blueprints & Templates

Hermod provides a library of pre-built "Blueprints" to jumpstart common data integration patterns. These can be imported with a single click and customized to your needs.

Examples include:
- **CDC to Elasticsearch**: Real-time synchronization of database changes to a search index.
- **API Aggregator**: Consolidate data from multiple external APIs into a single stream.
- **GDPR Masking & Routing**: Automatically redact PII and route high-value data to specialized sinks.

Browse the available templates in the `examples/templates/` directory or directly via the **Import Template** button in the Workflow Dashboard.

## Advanced Transformation Nodes

Beyond simple mapping and filtering, Hermod supports complex business logic within the pipeline:

- **WebAssembly (WASM)**: Execute logic compiled from Go, Rust, or C++ at near-native speed. Ideal for CPU-intensive transformations or proprietary algorithms.
- **Lua Scripting**: Embed lightweight, flexible scripts for dynamic data manipulation without external dependencies.
- **PII Masking**: Automatically discover and redact sensitive information (Credit Cards, Emails, SSNs) using a built-in regex-based scanner.
- **Stateful Aggregations**: Maintain running totals, counts, or windowed averages directly in the stream.
- **Database/API Lookups**: Enrich incoming messages by querying external databases or HTTP APIs in real-time.

### SQL Query Builder

The DB Lookup transformation and SQL sources/sinks share an interactive SQL Query Builder in the Workflow Editor (`ui/src/components/forms/SQLQueryBuilder.tsx`). It is optimized for writing and editing long queries:

- **Database Explorer**: Load tables, drill into columns (with types), and filter the table list. Click a table/column or the `+` icon to insert its name at the caret.
- **Caret-aware Quick Insert**: Keyword shortcuts (`SELECT`, `FROM`, `WHERE`, `AND`, `OR`, `JOIN`, `LEFT/INNER JOIN`, `GROUP BY`, `ORDER BY`, `HAVING`, `LIMIT`, `OFFSET`, `DISTINCT`) and the dynamic `{{.last_value}}` variable are inserted at the current cursor position instead of appended at the end.
- **Format Query**: A one-click formatter normalizes whitespace and breaks major clauses onto their own lines for readability.
- **Fullscreen Editor**: Expand the editor into a large modal for comfortable editing of long, multi-line statements.
- **Convenience**: Copy the query to the clipboard, see a live character/line counter, and run with `Cmd/Ctrl + Enter`.

### SQL steps have a time limit

A DB Lookup gives up on its database after **30 seconds** unless its **Timeout** setting
(Advanced tab, a Go duration such as `45s` or `2m`) says otherwise. The limit covers
everything the lookup waits on: the source's settings, a free connection in the pool, a
lock, and the answer, including a batched lookup's shared query. When it runs out the
query is cancelled and the message fails with `db_lookup: no answer from the database
within 30s`, so it takes the node's retry, `onError` and dead-letter path. A cache hit
waits on nothing and is not affected.

Without a limit a lookup that never got an answer, for example one queued in PgBouncer
for a server connection (`SHOW POOLS`, column `cl_waiting`) or blocked by a lock, held
its message until the stall watchdog restarted the workflow after 60 seconds, and every
message in flight then failed with `failed to execute lookup query: context canceled`.

When the wait was for a free connection rather than for the query, the lookup does not fail.
That covers Hermod's own long queries holding the database, and PgBouncer queueing for a
server connection. Hermod waits its turn and asks again, as it does for a busy sink, and the
**Runs** tab shows the step as having waited: for how long, and which workflows' steps held the
database at the time, each named when you can see that workflow. Only the step's final result
is saved, so a run whose lookup waited and then succeeded is not shown as failed. A lookup that
ran out of time with no sign of queueing still fails, because the query itself may be what is
slow.

Hermod does not leave that to a guess. When a lookup runs out of time with Hermod's pool free and
none of its own long queries in the way, Hermod checks at once and the error says what it found:

- **The query is slow.** The database answered a ping, so it was up with a connection to give,
  and Hermod read the query's plan (PostgreSQL; it plans and never runs the query). The error
  names what makes it slow, such as a full read of a large table or a function on the column
  that stops an index being used, with the index or rewrite that fixes it.
- **The query waited on a lock.** Even planning it had to wait, and the error names the table,
  the session holding an `ACCESS EXCLUSIVE` lock on it, its state (for example `idle in
  transaction`) and how long its transaction has been open. Never its query text.
- **The database is not answering.** It did not answer a ping within 3 seconds either: it is
  down, overloaded, or PgBouncer has no server connection to give. The step fails rather than
  hang.

A burst of timeouts on the same query shares one check, made at most once a minute, so a
database already in trouble gets one ping and one plan read, not one per message.

The **Runs** tab, a message's trace and the dead letters page show what Hermod found laid
out rather than as the error's one sentence: what happened, the evidence (the ping, how many
of Hermod's connections were busy, how many full table scans the plan has), and what to do as
numbered steps. For a column the query compares through a function, such as
`TRIM(lower(col))`, the first step is to compare the plain column, and the alternative is the
expression index for each one, grouped by table, each with its own SQL to copy. The last step is
raising the time limit, which is worth doing only when the query is meant to be that slow. The
figures and the full error are under **Technical details**; the error's own text, which logs
carry, is unchanged.

Execute SQL has the same **Timeout** setting (its step 5, *Time limit*). It has no
default: empty means no limit.

### Previews run in a rolled-back sandbox

Any role may simulate a saved workflow: **Test** on the workflow's details page calls
`POST /api/workflows/{id}/test`, which runs the flow as stored, for any signed-in user
with access to its vhost. Simulating a graph the request supplies
(`POST /api/workflows/test`, the editor's **Test**) stays an Editor's, because that graph
could run any SQL or call any API the vhost's connections reach. On the details page any
role may also click a step to see its settings, read only.

**Simulate**, **Run Preview** and the SQL builder's preview never commit. A preview run
carries a sandbox (`pkg/infra/sqlutil/sandbox.go`): Execute SQL, DB Lookup and SCD get
their database through `sqlutil.Use`, which outside a preview is the connection pool as
before and inside one is a single transaction on that pool, opened on first use and
rolled back when the run ends. Later steps in the same run see the rows earlier steps
wrote, because they share the transaction, and nothing reaches the real table.

- On PostgreSQL each statement runs behind a savepoint, so one failing step does not
  abort the transaction for every step after it. A step's own transaction (SCD) becomes
  a savepoint too, so its commit stays inside the preview.
- Statements that would escape the rollback are refused in a preview: `COMMIT` and
  `ROLLBACK`, more than one statement, opening a transaction, and DDL or procedure calls
  on MySQL, Oracle and Snowflake, which commit on their own.
- ClickHouse cannot roll back a write, so a preview there runs reads only.
- Steps whose write is not to a database are skipped in a preview, with the record passed
  on as though the write had landed: a sequential sink writes nothing (it found the
  running engine's sink, so simulating a live flow delivered the sample to the real
  destination) and follows its `success` branch, or its `error` branch under **Test as
  failed** (see [Continue after a sink's write](#continue-after-a-sinks-write)); an Approval step records no approval
  (one could have been approved, sending the sample on to the sinks) and stops the
  message as it would; Redis Set writes no key. Their settings are still checked.
- Lock waits are capped at 5 seconds for the preview's connection (`SET LOCAL
  lock_timeout` on PostgreSQL; MySQL and SQL Server are reset before the connection goes
  back to the pool).
- DB Lookup skips the shared lookup cache and batching in a preview, so it never answers
  with, or keeps, a row the preview is about to roll back.
- A preview that fails after a write still rolls the write back. When a node after an
  Execute SQL fails, the run ends there: the failure is reported on that node, the nodes
  after it are reported skipped rather than run on its output, the transaction is rolled
  back and its connection returned to the pool, and the same preview can be run again
  straight away.
- The preview's transaction is bound to the request, which has a 30-second limit, while
  its steps run on until the run ends. A step that reaches the database after the limit
  does not run: it fails saying the preview's database work was already rolled back, and
  why ("the preview ran past its 30s time limit", or the request having gone away).

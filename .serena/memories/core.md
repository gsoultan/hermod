### Hermod — memory index

Read this first, then only the memories a task actually needs.

**What Hermod is.** A self-hosted data integration and streaming platform: Go
backend, React 19 UI, single binary. Its defensible position is real-time
Postgres CDC with a visual DAG editor, self-hosted, no JVM and no Kafka cluster
required — not connector count. README.md leads with that.

**Maturity is tiered, and the tiers are load-bearing.** 42 source and 47 sink
connectors are *not* equally deep. README.md's connector table assigns GA / Beta /
Experimental on evidence (GA requires a test against live infrastructure). Moving
a connector up means adding the evidence, not editing the table. Before
recommending a connector for production, check the tier.

**Claims must match code.** The most expensive problem this codebase has had is
documentation ahead of implementation — a README promising LogMiner CDC and Kafka
2PC that the code did not implement. Delivery is **at-least-once** with sink-side
idempotency. 2PC has a real coordinator (`pkg/engine/twopc`) driven by the
transactional sink group, with a durable log, start-up recovery and a reaper —
but PostgreSQL is still the only sink implementing `hermod.TwoPhaseCommit`, so a
group can only span PostgreSQL destinations.
Oracle and DB2 are watermark polling, not log-based CDC — inserts only. If you
find a claim that outruns the code, fix the claim.

### Memories

- [Scale load tests](scale_load_tests.md) — `internal/test/scale`: idle cost per
  workflow and thousands of workflows on one real database; the import trap that
  turns steps into silent pass-throughs; today's baseline.
- [RabbitMQ sink: queue or exchange](rabbitmq_sink_exchanges.md) — exchange types,
  bound queue, mandatory+confirmed publishes, the channel-closed reconnect, form gate.
- [What a saved workflow node may hold](workflow_node_hygiene.md) — `nodeclean`
  drops connection copies and editor state, moves typed step credentials to
  `WF_…` vhost secrets, and sweeps old rows at start-up; the UI mirror.
- [Per-vhost history retention](vhost_history_retention.md) — a vhost limits its audit log,
  workflow versions and decided approvals; how audit rows get a vhost; the Pebble key trap.
- [Self-update](self_update.md) — Settings → Updates: GitHub release check,
  automatic/manual/off, checksum + `--version` smoke test, atomic swap, exit 75
  restart, and the boot guard that rolls back after three failed starts.

- [Renaming a vhost](vhost_rename.md) — everything is keyed by the vhost's
  name, not its id; `UpdateVHost` carries a new name to every table (SQL in one
  transaction, Mongo re-runnably), and where to register a new vhost-keyed table.
- [Restarting a workflow under load](restart_under_load_delivery.md) — the
  300-producer branching load test, and the four ways a restart lost or
  repeated data: source closed before the drain, no final slot confirm,
  highest-not-lowest CDC acks, and a stop mid-split acking the message.
- [mimir-server as a model backend](mimir_server_model_backend.md) — `BackendMimir`
  in `pkg/ml/inference` through the mimir Go SDK; one call per row by column
  name, the API key is a vhost secret, `RemoteModel` is the server's opaque
  model id, and `ListMimirModels` feeds the form's Fetch models button.
- [What an idle Hermod spends](idle_footprint.md) — the 2026-10-31 resource
  audit: timers that re-wrote unchanged rows, an unindexed 5s scan, and maps
  keyed by deleted workflows and sources; what was fixed and what was left.
- [prepareWorkflowNodes writes the nodes it is given](prepare_nodes_mutates_in_place.md)
  — copy `wf.Nodes` (`ownNodes`) before preparing a workflow; the
  dead-letter drain and StartWorkflow did not, and raced its other readers.
- [Environment promotion checks and the image's config volume](environment_promotion_deploy.md)
  — connections are checked at preview, at receive and again at approval; why
  the third exists, and why `/var/lib/hermod` is chowned in the image.
- [SQL previews run in a rolled-back sandbox](sql_preview_sandbox.md) — any node
  that runs SQL must get its database through `sqlutil.Use`, or its preview
  commits for real; savepoints per statement, the refused statements, and why
  ClickHouse previews read only.
- [Summarize, Translate and the AI templates](ai_summarize_translate_and_templates.md) — one call
  for all translated fields, the approval `brief`, how templates are tested, and a gopher-lua
  concat crash to write around.
- [Short Link step](short_link_step.md) — makes links on a short server through short-sdk; what the
  request id is made of, and why a preview makes none.
- [Browser Robot step](browser_robot_step.md) — drives Chrome over DevTools; approval means
  starting again, why a selector takes no tokens, and where its pictures are kept.
- [Redis Lookup and Redis Set](redis_set_and_lookup.md) — both writers share
  `pkg/infra/rediskv`; a key whose token is missing is refused, NX is SET-only,
  and a batch goes out in one MULTI. All Redis access is on caduceus's `redis` client
  (go-redis is gone); see caduceus_migration.md, step 5.
- [Change capture retention watch](cdc_retention_watch.md) — slots, SQL Server capture
  jobs and binlog readers nobody reads, on Home, the Diagnosis tab and in alerts; read only,
  never drops a slot.
- [The performance advisor](performance_advisor.md) — recommendations on the Tuning
  tab, fixes as proposals, before/after, the optional AI explanation.
- [The Tuning tab and the optimizer](tuning_metrics_and_optimizer.md) — how
  ErrorRate and Backpressure are computed, the optimizer's AI pass is off by
  default, and the chaos monkey that injected 10s sink failures (removed).
- [Average latency](latency_figure.md) — per-message processing time less any
  time paused on a failure, averaged across workflows; shown in ms, s, min or h
  by size (`latencyParts`).
- [Public endpoint limits](public_endpoint_limits.md) — webhook bodies capped
  before and after decompression, history saved only after auth with
  credentials redacted, the 16 MiB API body ceiling, FTPS certificate checks.
- [About page and copyright](about_page_and_copyright.md) — `/about`, reachable
  from Settings and the account menu; its notice must match LICENSE.
- [A flow's view and editor](flow_view_and_editor_layout.md) — one frame and one
  live store for both pages, `stepLive.tsx` shared with `BaseNode`, FormRow's
  container queries, and why the Traces panes are a CSS grid.
- [execute_sql returned rows](execute_sql_returned_rows.md) — `resultField` is
  opt-in, the result is read to its end, and Live Preview executes the
  statement inside a rolled-back sandbox (it committed before #339).
- [List variables in SQL templates](sql_template_list_variables.md) — why
  `IN ({{.ids}})` expands but `= ANY({{.ids}})` must not, the 65535 cap, and how
  a list gets built in the first place.
- [sqlutil owns dialect differences](sqlutil_owns_dialect_differences.md) —
  row limits, placeholders and quoting live in one place; the Oracle `ROWNUM`
  row-skipping bug is why.
- [Dashboard and vhosts](dashboard_vhost_scope.md) — `Handler.DashboardVHost` holds the stats,
  history and stream endpoints to the caller's vhosts; what "all" means for a non-administrator.
- [Connector conformance suite](connector_conformance_suite.md) — the contract
  every source and sink must pass, the defects it found, and the two traps
  (vendor hostnames, unroutable addresses) that make it slow.
- [User roles](user_roles.md) — the ladder Viewer < Operator < Editor < Administrator;
  an Operator may also turn workflows on and off and replay; check capability, never `== Viewer`.
- [Connector credentials and roles](connector_credentials_by_role.md) — a Viewer or Operator gets
  `[REDACTED]` from the source and sink read endpoints; Editors get the stored value.
- [Viewers simulate saved workflows](viewer_simulation.md) — any role may simulate a saved
  workflow by id and open a step's settings read only; which nodes skip their writes in a
  preview (`sqlutil.Sandboxed`), and which still make outbound calls.
- [Session auth is cookie-only](session_auth_cookie_only.md) — the JWT is not
  reachable from JavaScript; streams authenticate by cookie; logout is real.
- [Missing secrets in a step](step_missing_secrets.md) — `checkStepSecrets` refuses to start a
  workflow whose step reads a secret with no value and no fallback; `secrets.RequiredReferences`.
- [Many workflows on one PostgreSQL source](shared_postgres_source_pool.md) — one
  shared pool per DSN per worker, poll releases its connection before delivering,
  first-poll jitter, PgBouncer/proxy detection by server port, CDC tried through PgBouncer.
- [Platform storage on storm](storm_platform_storage.md) — the metadata store is moving
  table by table from hand-written SQL to storm; `agents` is done. One generated tree per
  engine (`stormgen/pg`, `stormgen/lite`) picked at start-up; PostgreSQL needs
  `sql.WithDSN` for storm's own pool. MySQL/MariaDB metadata stores fail Init today.
- [The registry's database/sql pool](registry_sql_pool.md) — DB Lookup / Execute SQL use a
  second, separate pool (20 or `pool_max_conns`); `pool_*` keys must be stripped before pgx
  sends them to the server; own PgBouncer probe; ping at most every 30s.
- [Postgres sink and polling](postgres_sink_and_polling_updates.md) — singleflight
  connection dedup, non-CDC polling, PgBouncer compatibility.
- [Postgres source: stop inside a transaction](postgres_source_stop_inside_transaction.md) —
  why a clean stop reads on to the Commit, and the two cases where it must not.
- [Field encryption transformations](field_encryption_transformations.md) —
  `encrypt`/`decrypt`, the `enc:v1:` tag that makes re-runs idempotent, why
  validation cannot live in `Prepare`, and the inline-key risk.
- [Message payload decoding](message_payload_decoding.md) — a body that is not a
  JSON object is exposed under `payload`; `SetAfter` is a no-op alias for
  `SetPayload`, and the real data loss was an ignored unmarshal error in both
  `MarshalJSON` and `ToMap`.
- [Reachability tests](reachability_tests.md) — a feature configured through storage
  needs one test that starts from storage; three shipped bugs had full unit and
  integration coverage of the parts and none of the assembly.
- [dashboard_history footprint](dashboard_history_footprint.md) — the only
  append-only table; measured 21 -> 14.08 MB/week/series, the env knobs that
  shrink it, and why ErrNotSupported is a storage decision.
- [Form source](form_source.md) — also how long completed submissions are kept
  (`form_submission_retention_days`, default 30) and why only completed ones go.
- [Retention sweeps and trace growth](retention_sweep_and_trace_growth.md) —
  `time.ParseDuration` cannot read the UI's default `7d`, so the trace purge
  silently never ran and PostgreSQL grew 50 GB in hours.
- [Avro: hamba's decoder is forbidden](avro_decode_is_forbidden.md) — the
  archived `hamba/avro` has three unfixed decoder DoS advisories, so Hermod
  decodes with its own bounded `pkg/infra/avrodecode`; hamba still parses and
  encodes. Three guards ban its decoder, and the two older ones covered one
  package only. Note the zero-width `null` trap.
- [The metis connectors](metis_connectors.md) — a BPMN engine source and sink;
  why a 5xx is an *unknown* outcome here but a refusal in panmail, the
  time-plus-ties cursor, and the unpushed SDK the `go.mod` replace depends on.
- [The metis external-task source](metis_external_task_source.md) — Hermod runs
  a BPMN step: fetch-and-lock is `Read`, completing the task is `Ack`, and not
  acknowledging is the redelivery.
- [An acknowledgement is not always a success](ack_is_not_always_a_success.md) —
  the engine acks messages it *parked*, not just ones it delivered. Read
  `_hermod_failed_at`; `_hermod_dead_lettered` misses the sink-outage case.
- [How the editor captures a source sample](editor_sample_capture_path.md) — an
  empty "Available Fields" list is an upstream sample problem; Test Connection is
  what fires sampling, `SamplePanel` is dead code, and a failed sample is only a
  toast. One refresh now carries a new sample through every node's fields and
  Live Preview. It sends a `partial` run with per-source-node `messages`; the
  toolbar Test stays strict on purpose.
- [Webhook and GraphQL credentials](webhook_credentials.md) — `api_key` and
  `secret` on a webhook source, both checked; an unreadable store is a 503, not
  an open endpoint.
- [Synchronous responses](sync_responses.md) — `response_mode: sync` on a webhook
  or gRPC source; `pkg/comm/reply` carries the outcome from `processMessage` back
  to the waiting caller by an id on the message, taken off before any sink sees it.
- [Filtered is not unroutable](filtered_messages.md) — the traversal says why a
  walk ended (`Filtered` / `Unaccounted`); only a wholly deliberate drop is
  acknowledged, and the three verdict markers are stripped from incoming records.
- [Push sources hold a path](push_source_path_registry.md) — gRPC, webhook,
  GraphQL and form share `sourcebuf.PathRegistry`; a source built while another
  holds the path waits and takes over on its first Read, so a probe takes nothing.
- [Scheduled runs](scheduled_runs.md) — cron runs one at a time, carries
  `{{meta.last_success_at}}` (moves only on success, kept in source state);
  every source wrapper must pass `hermod.RunFinisher` on.
- [Busy is not failed](busy_is_not_failed.md) — wrap `hermod.ErrBusy` (or
  `hermod.Busy` with Retry-After) and the engine waits it out: no retries spent,
  no breaker, no stall restart, sink shows `waiting`. Steps too, through the
  `hermod.BusyWaiter` the engine puts in the context.
  no breaker, no stall restart, sink shows `waiting`.
- [Permanent refusals](permanent_refusals.md) — wrap `hermod.ErrPermanent` and the
  retry decorator, the engine's retry loop and the circuit breaker all skip it;
  without a dead-letter sink the backoff wait is kept so redelivery cannot spin.
- [Sink form fall-through, and the panmail sink](sink_form_fallthrough_and_panmail.md)
  — `configComponents[type] || 'database'` silently rendered the database form
  for twelve sink types, making two of them unconfigurable; and why the panmail
  sink keeps its idempotency claim when a send's outcome is unknown.
- [A config list reaches the engine in two shapes](node_config_list_shape_drift.md)
  — `updateNodeConfig` does not serialise, so `SwitchConfig`/`ConditionConfig`
  save a raw array where `RouterEditor`/`FilterDataConfig` save a JSON string;
  reading only the string form left an empty list, which `switch` reads as
  "default" and `EvaluateConditions` reads as `true`. Fuzzy Lookup's options
  were the same fault, and Term Extraction's form wrote keys its node never
  read.
- [What a condition actually compares](condition_value_shapes.md) — fields are
  JSON-normalised first (`[]byte` becomes base64), and `stringify` renders a
  number the way JSON does rather than `%v`, which spelled 1704207845 as
  "1.704207845e+09". A `{{ }}` in the value reads like the field (it used to
  render `after.`/`before.`/`meta.` as `""`); an If node with no conditions, a
  blank field or an unknown operator is refused on save and start, not in the
  engine; the traps that still read as "always false". The TS twin is dead code.
- [The function picker](expression_function_picker.md) — one catalog
  (`ui/src/lib/expressionFunctions.json`) a Go test holds to `CallFunction`'s
  switch and to each example's result; the audit of which node fields evaluate
  a call; `evaluator.OutputField`, which refuses a call with no target field
  where five nodes wrote to a field named after the expression; `time.now()`
  is text and `nwo()` is null, with no error.
- [Expression functions: one evaluator](expression_function_parity.md) —
  `CallFunction` is the only evaluator the product runs; every preview is
  answered by the server, and the TypeScript one in `transformationUtils.ts` is
  dead code. `testdata/functions/` is its contract; `split` shares `SplitText`
  with Data Conversion's Array target.
- [panmail: email, push and WhatsApp channels](panmail_channels.md) — one sink, a
  `channel` key; why the email key must never change, why push/WhatsApp always
  forward a derived key, and why JSON fields are rendered value by value.
- [panmail: templated routing fields](panmail_templated_routing_fields.md) — why
  templating `base_url`/`api_key` turns the SDK client into a per-message
  resource and its cache into a map keyed by row data, the mandatory
  `allowed_hosts` bound, and why a *static* gateway must stay out of the derived
  idempotency key.
- [The FCM sink](fcm_sink.md) — FCM's one-destination and 4096-byte rules, why
  batching is opt-in when there is no idempotency key, and the `option.WithEndpoint`
  seam that makes the wire format assertable.
- [Telegram setup](telegram_setup.md) — the guided form shared by the sink and alert
  settings, the chat-finder and test-send routes, why getUpdates never takes an offset, and
  why setup errors answer 400 rather than 401.
- [The gRPC source](grpc_source_ingress.md) — one fixed service and no user
  `.proto`, keys read from the current store per publish and an unknown path
  refused, and the open bug where Test Connection takes the path from a running
  workflow.
- [A jsonb column has two shapes](jsonb_shape_differs_by_path.md) — pgx decodes
  it to an object on the snapshot path, pgoutput hands it over as a string on the
  CDC path, and an unchanged TOASTed one is dropped from the UPDATE image
  entirely.
- [What a DB Lookup miss says](db_lookup_miss_messages.md) — `no value for key
  path ""` was a query that returned no row; misses now describe what ran, name
  empty tokens, and tell a NULL column from a missing row.
- [The lookup cache is a second write path](lookup_cache_fast_path.md) — a
  cache hit skipped `flattenInto`, and with no TTL set that meant every message
  after the first; the test fake that "caches" nothing could never catch it.
  The key itself was worse: built from *unresolved* template text, so in query
  mode every message in a workflow shared one entry. Same class in `api_lookup`
  (headers and the credential applied after the key) and in the batcher closure.
  When auditing a cache key, list every input applied *below* where it is built.
- [Reading a message trace](message_trace_shape.md) — `workflow_start` and
  `router` are engine pseudo-nodes, the `router` *is* the whole traversal, and
  `before_data` is not stored but reconstructed from the previous step's
  `after`. Query `message_trace_steps` before theorising about stale data.
- [Workflow dependency references](workflow_dependency_references.md) — a
  workflow names its sources in four places, not one; walking nodes for
  `type == "source"` is the wrong answer, and the source delete guard still
  gives it.
- [SMTP template time helpers](smtp_template_time_helpers.md) — `.Format` and
  `.In "Asia/Jakarta"` on a column, and the two shapes (CDC text vs pgx
  `time.Time`) both of them have to read.
- [MySQL failover by GTID](mysql_gtid_failover.md) — how the source knows which
  transactions it has read, when it still stops, and the canal traps behind it.
- [Change capture pre-flight](cdc_preflight.md) — Test Connection also reads
  the database's CDC readiness (`internal/advisor/preflight`); a red check
  blocks Save with CDC on, never polling, and nothing is ever changed on the
  database.
- [`use_cdc` is opt-out](use_cdc_is_opt_out.md) — a source with no key is a CDC
  source; one definition (`hermod.SourceAllowsDirectQueries`) now gates both
  `db_lookup`'s `sourceId` and a `batch_sql` source's `source_id` delegate.
- [A `column.<path>` key is identity *and* order](column_map_is_identity_and_order.md)
  — one string names the target, identifies the row and carries the list order,
  which is three bugs: renaming re-appended (so typing scattered characters
  across rows), renaming onto a taken path ate a row, and ranging the Go map
  gave a different apply order per message. Blur fires *before* the click that
  caused it, so a pending edit cannot be flushed there.
- [What a `set` / `advanced` value means](set_node_values.md) — a string is an
  expression, a string holding `{{` a template, an object or array a JSON
  document whose text is read only when it starts with `source.` or holds `{{`
  (`"007"` must stay text). The node used to hand its configured object to the
  message by reference, so a later node's write leaked into the next message.
- [What a worker reports about its machine](worker_resource_reporting.md) — capacity at
  registration, load only from the health check; zero means "did not say"
- [The workflow Reliability Policy](reliability_policy.md) — dry-run means read
  normally, write nowhere (the DLQ included) and acknowledge nothing, with a
  resumed message the one exception; the DLQ threshold is edge-triggered from
  the engine because dead-lettering changes no status; `hasConfigChanged` is the
  only path a setting reaches a running engine, and `DrainDLQ` swaps the source
  under the read loop.
- [When a message fails](pause_on_failure.md) — `on_failure` is dead_letter,
  leave_on_source or pause; a pause holds the message unacked, shuts the gate
  on new messages, and lives on the workflow's `halt` record so any process can
  answer it (`POST /halt/resolve`, applied by the worker's sync).
- [Fan-out, and the two foreaches](fanout_traversal_and_two_foreaches.md) — the
  traversal carried one message per node, so a foreach node delivered its first
  item and dropped the rest (and with a `collect` downstream, delivered nothing
  at all). Cloning per item also copied the whole array onto each clone, so the
  cost was O(N²): 5.64 GB for a 4000-line order, now 8.41 MB. Also: two different nodes are called foreach, `transType` cannot tell
  them apart, and the settings modal's hand-written node-type list left nine node
  types with no editor at all.
- [Sources that poll](polling_sources.md) — which sources have no change log reader, what `use_cdc`
  off really means for them, what they miss, and the unordered first poll.
- [Watermark-on-read in the polling sources](watermark_on_read_api_sources.md)
  — all eleven fixed via `pkg/infra/ackwatermark`; `googleanalytics` is a false
  positive on an exemption list with a staleness check. A grep found eight of
  these, an AST gate found four more. `file` needed a different shape: the unit
  acknowledged is the file, not the row, and a message ID cannot identify a row
  across files.
- [Reading one field cost a whole row](field_access_cost.md) — `GetValByPath`
  marshalled the entire data map to JSON per field access, so a 6-placeholder
  sink mapping on a 128-column row cost 106us and 1763 allocations; the JSON
  round trip is also what normalises int -> float64, so the fast path needs a
  parity oracle.
- [What the engine allocates per message](engine_allocation_profile.md) — 69
  allocations per message with no transformations at all; a `Debug` line's
  arguments and a `batchBytes` sum nothing read were 57% of it, and how to
  profile it (`pprof -list`, not `-top`).
- [`data_conversion` holds a list of rows](data_conversion_row_list.md) — one node
  now retypes several fields, each to its own target type, with `On Error` a
  node default any row may override. The list is authoritative by *presence*,
  not length (an empty list converts nothing), and writes are staged so a failing
  row cannot hand a half-converted message to a sink on `onError: continue`.
  A date row reads with `format` and writes with `outputFormat`; the one
  "Date Format" it used to have only ever read, so a chosen format changed nothing.
  `timeZone` writes in a named zone and reads zone-less values in it.
- [api_lookup request bodies are resolved inside the JSON](api_lookup_json_body.md) —
  a whole-token string that resolves to an object or array is sent as itself
  (jsonb), everything else is escaped, and literals are kept byte for byte;
  `Content-Type: application/json` is added by default, and a refusal carries
  the reply.
- [A write to `after.<column>` lands in the row](after_image_writes.md) — it used
  to make a one-field `after` object that became the after-image, so every
  `{{.after.x}}` downstream went out `""`. A refused `api_lookup` now names its
  empty tokens, and the editor counts the nodes a Test's input skipped.
- [A SQL template resolves paths like every other template now](template_sample_shape_differs_by_path.md)
  — `{{ }}` tokens walked the data map while everything else in Hermod used the
  evaluator, so `after.x` returned rows in the editor's SQL builder and bound
  NULL in the node that ran the same text. Fixed with a resolver seam; the
  builder now agrees with the engine *by construction*, and the round-trip
  parity oracle is the shape to copy.
- [What a test run reports, and what the canvas draws](simulation_path_contract.md)
  — the canvas highlights the path from `taken_edges` and `skipped` on each step,
  never by re-deriving branch routing in TypeScript; an unreached node still says
  `filtered`. Which edges a branch takes is one function,
  `traversal.TakesEdge`, shared by the engine and the simulation; the copy the
  simulation used to keep is how a simulated router came to take every route.
- [Pebble time keys](pebble_time_keys.md) — log and audit rows are
  `<prefix>:<MaxInt64 - nanos>:<id>`, newest first; purge is one `DeleteRange`;
  the first scheme went negative and is rekeyed on open. The store is on caduceus's
  `pebble` driver; a Pebble v1 store is upgraded in place on open (caduceus_migration.md,
  step 6).
- [A failed request's error quotes its URL](connector_errors_quote_their_url.md) —
  net/http strips only a userinfo password, so a token in the path or query, or a
  webhook URL, rode every network error into the workflow status and the alert
  fanned out to every channel. `httpclient.RedactURLError` at the call site;
  the social connectors' audit findings (2026-09-27) are listed there too.
- [Secrets: one path, prefix only](secrets_env_prefix.md) — `env()`/`secret()`
  in any expression and a connector's `secret:X` read the configured manager,
  and the env manager reads only `HERMOD_SECRET_*`; `env('HERMOD_JWT_SECRET')`
  used to return the JWT key to any editor. Expression lookups are cached
  (60 s, 256 keys, 2 s timeout); `HERMOD_SECRETS_ALLOW_UNPREFIXED` is the
  one-release escape hatch.
- [Vhost enforcement on actions](vhost_enforcement_on_actions.md) — `inVHost`,
  `VHostScope`, `AgentOnly`: toggle, delete, logs and streams are held to the
  caller's vhosts, and a route guard test keeps new `{id}` routes wrapped.
- [AI connections and residency](ai_connections_and_residency.md) — a vhost's
  saved AI providers, referenced by name, and the rule on where its data may
  go; every new AI caller must pass the gate.
- [A vhost's own secrets](vhost_secrets.md) — saved from the Secrets page,
  encrypted, read by that vhost's workflows first and the global manager after.
  The engine marks each message with its workflow's vhost (not data, not
  metadata); the API never returns a value, so the preview endpoints are where
  the vhost check matters. Test Connection still reads the global manager only.
- [Audit trail redaction](audit_trail_redaction.md) — `RecordAuditLog` writes to
  `logs.data` and `audit_logs.payload`; credentials become `[REDACTED]` by the
  `configsecrets` key rule read in any spelling.
- [Branches that meet again](branch_rejoin_join_barrier.md) — the join
  barrier pruned a node whose last in-edge was a prune even with a message
  waiting in it, so a condition's straight-to-sink branch lost every message
  when its edge was drawn first; the simulation walks the graph differently and
  could not show it. `Fired` is not delivery, and a mock that skips `Retain()`
  corrupts the message pool for *other* tests.
- [Changes missing](changes_missing.md) — a CDC log that moved on past the
  last change read (SQL Server cleanup, purged MySQL binlog, lost PostgreSQL
  slot) stops the flow with `error:changes_missing` until a person re-reads or
  accepts the gap; acceptance is recorded as `gap_accepted_lsn` = `Key()`.
- [AI cost and answer cache](ai_cost_and_answer_cache.md) — calls are priced as
  they happen and counted in message metadata; `ask` caches in memory and a hit
  still asks the budget; `Size` runs a node in capture mode; AI previews run
  only on demand because each one is billed.
- [Read File step](read_file_step.md) — reads a form upload (or any base64,
  text or bytes) as Excel, ODS, CSV/TSV, JSON/NDJSON, XML, text or Word text;
  contents decide the format; Excel is a streaming scanner, not tealeg; zip
  inflation, rows, cells and text are capped; base64 dropped once read.
- [hermod-agent](hermod_agent.md) — the separate device data agent: spool,
  framing, serial/TCP/UDP/Modbus/HID readers, detection, mDNS and opt-in
  subnet discovery, commands, self-update, uplink stream. It may link only
  its own packages and `pkg/agent/proto` (guard test). Runs as a service on
  Windows, Linux, macOS and FreeBSD (`-service install`); released for 21
  OS/arch targets, built in CI job `agent-platforms`. Hermod side:
  `internal/agenthub` (service, ack ledger, commands, REST), `agents`
  table/collection, Agent source `pkg/comm/source/agent`, Agent device sink
  `pkg/comm/sink/agent`. UI is not built yet.

### Gates

`go build ./...` · `go test -race ./...` · `golangci-lint run ./...` (ratchets on
new code only; backlog is clear) · `govulncheck ./...` (3 accepted `hamba/avro`
findings, reachability-analysed in SECURITY.md) · `bun run typecheck` ·
`bunx vitest run` · `bunx playwright test` against `./scripts/dev.sh --sqlite`.

[The security gate and runner memory](ci_security_gate_memory.md) — why CI scans once,
and what a job whose runner ran out of memory looks like.

`golangci-lint` and `govulncheck` live in `$(go env GOPATH)/bin`, which is not on
the agent shell's PATH — export it, and never read a bare exit 0 from a gate as
proof it ran.

# Sink chaining (a sink that continues after its write)

A sink node with `sequential: true` writes inline (nodes/core/sink.go) and passes the
record on through `success` (Written) and `error` (Failed). Off, the node is a
pass-through and the engine's background writers deliver it.

## Where the pieces are
- `prepareWorkflowNodes(ctx, nodes, edges)` calls `markSinkChains`
  (registry/sink_sequential.go), which sets `_chained` (has an outgoing edge),
  `_failed_routed` (an outgoing edge labelled `error`), `_answer_field` (type default) and
  `_answer_keys` (preview sample keys). Every caller must pass edges.
- Inline writes go `Registry.WriteSinkInline` -> `Engine.WriteInline`
  (pkg/engine/inline.go): the sink's retries, busy wait, no retry of `ErrPermanent`, the
  sink writer's circuit breaker. Replays use the walk's sinks from ctx (`withWalkSinks`)
  and retry with `walkRetryPolicy(wf)` (workflow settings, else 3 x 100ms doubling to 5s),
  never a refusal.
- The traversal's `RoutesFailure` / `takeFailedOutput`: a handled failure is reported
  (`ReportFailure`, counts toward error rate, alerts, breakers), acknowledged, not
  dead-lettered, not paused, logged once as WARN.
- Answer contract in the root package: `AnsweringSink` (`WriteAnswer`, `AnswerField`),
  `AnswererOf` unwraps decorators (`Unwrap()` on TracingSink and RetrySink),
  `CapAnswer` (100 list items + `<key>_count`, 4 KB text), `FailureAnswer`
  (`error` through `SafeErrorText`, `error_code`, `attempts`).
- Field precedence: node `answerField` -> live sink's own (unless "answer") ->
  `_answer_field` -> "answer". Defaults by kind: messaging `sent`, databases `row`,
  queues `published`, HTTP `response`, SaaS `record`, file/object stores `stored`.
- Reporting from deep inside Write: `hermod.WriteReporting(ctx, msg, s.Write)` gives the
  write an `AnswerSlot` (`hermod.AnswerTo(ctx)`; nil and a no-op without one). SQL sinks
  use `sqlutil.WithWriteResult`/`RecordResult`; HTTP-reply sinks `httpclient.ReportID`.
  Read a reply body only when `AnswerTo(ctx) != nil`.
- Unknown outcome: `hermod.OutcomeUnknown(err)` (ErrOutcomeUnknown + ErrPermanent, so
  no retry, `error_code` `unknown`) when `httpclient.SentButUnanswered(err)` on a send
  with no idempotency key (Telegram bot, Slack/Discord webhooks). Discord bot uses a
  nonce from the message id; Slack bot tags posts with metadata and looks for the tagged
  post before retrying an unanswered one.
- PostgreSQL: `WriteAnswer` adds `RETURNING *` only when an answer is asked (ctx slot
  `withReturning`), skips COPY then. `PreviewAnswer` writes in a transaction it rolls
  back; only types in `previewedByWrite` use it (postgres, yugabyte, mysql, mariadb,
  mssql, oracle, sqlite). The four `database/sql` sinks end their transaction with
  `sqlutil.Finish(ctx, tx)`, which rolls back under `sqlutil.WithPreview`. MySQL and
  Oracle commit DDL implicitly, so their `ensureTable` returns early when
  `sqlutil.Previewing(ctx)`; SQLite and SQL Server run it (rolled back) but do not
  cache the table as verified.
- Preview: `hermod.WithFailingWrites` (SimulationInput.FailWrites, HTTP `fail_writes`)
  makes a continuing sink take Failed with `ErrPreviewFailure`.
- UI: `components/workflow/Sink/sinkAnswer.ts` mirrors the engine tables;
  `SequentialSection` is offered on every sink (`canContinue` is any typed sink); a kind
  with no own answer passes on the common fields. `previewsByWrite` mirrors
  `previewedByWrite`. The column picker (ColumnMappingEditor) groups fields as Record and
  "Answer from <sink>" using each available field's `from`.

## Rules
- Unchained paths must add no allocation and no clock read: an inline write with
  `wantAnswer=false` is only the write (BenchmarkWriteInlineWithoutAnswer = 0 allocs,
  BenchmarkSinkExecutorUnchained).
- Edges out of a non-continuing sink: save validation warns (`sinkOutputIssues`), runtime
  still follows them. Do not make it refuse; that breaks existing workflows.
- A new answering sink: implement `WriteAnswer`/`AnswerField`, add its type to
  `answerFieldByType` and `answerKeysByType`, and to `FIELD_BY_CATEGORY`/`KEYS_BY_TYPE`
  in sinkAnswer.ts. `TestAnswerTableMatchesTheSinks` builds each kind bare (the table's
  kinds plus a list of others) and fails if its AnswerField, its keys or its
  PreviewingSink-ness disagree with the tables. A kind missing from the factory's
  CreateSink switch fails with "unsupported sink type" at start: Pinecone and Milvus
  were offered by the editor but unbuildable until `factory/vector_sinks.go`.

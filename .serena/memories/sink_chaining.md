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
  sink writer's circuit breaker. Replays use the walk's sinks from ctx (`withWalkSinks`),
  once, no retry.
- The traversal's `RoutesFailure` / `takeFailedOutput`: a handled failure is reported
  (`ReportFailure`, counts toward error rate, alerts, breakers), acknowledged, not
  dead-lettered, not paused, logged once as WARN.
- Answer contract in the root package: `AnsweringSink` (`WriteAnswer`, `AnswerField`),
  `AnswererOf` unwraps decorators (`Unwrap()` on TracingSink and RetrySink),
  `CapAnswer` (100 list items + `<key>_count`, 4 KB text), `FailureAnswer`
  (`error` through `SafeErrorText`, `error_code`, `attempts`).
- Field precedence: node `answerField` -> live sink's own (unless "answer") ->
  `_answer_field` -> "answer". Defaults: messaging `sent`, databases `row`.
- PostgreSQL: `WriteAnswer` adds `RETURNING *` only when an answer is asked (ctx slot
  `withReturning`), skips COPY then. `PreviewAnswer` writes in a transaction it rolls
  back; only types in `previewedByWrite` use it.
- Preview: `hermod.WithFailingWrites` (SimulationInput.FailWrites, HTTP `fail_writes`)
  makes a continuing sink take Failed with `ErrPreviewFailure`.
- UI: `components/workflow/Sink/sinkAnswer.ts` mirrors the engine tables;
  `SequentialSection` is offered by `canContinue` (or when the node already continues).

## Rules
- Unchained paths must add no allocation and no clock read: an inline write with
  `wantAnswer=false` is only the write (BenchmarkWriteInlineWithoutAnswer = 0 allocs,
  BenchmarkSinkExecutorUnchained).
- Edges out of a non-continuing sink: save validation warns (`sinkOutputIssues`), runtime
  still follows them. Do not make it refuse; that breaks existing workflows.
- A new answering sink: implement `WriteAnswer`/`AnswerField`, add its type to
  `answerFieldByType` (and keys for previews), and to `CONTINUABLE` in sinkAnswer.ts.

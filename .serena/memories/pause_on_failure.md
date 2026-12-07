# When a message fails: dead letter, leave on source, or pause

`Workflow.OnFailure` (`on_failure`) is what happens to a message after its last
try: `dead_letter` (park it on the Dead Letters page and move on),
`leave_on_source` (never acknowledge it, so it comes back after a restart; later
messages still go through) or `pause` (hold it and write nothing after it until
someone answers). Empty means "decided by the old `dead_letters` switch", read
through `Workflow.FailureMode()`; `KeepsFailedMessages()` is what decides whether
the engine gets a dead-letter sink, and pause needs one because a skip parks
there. Saving a workflow (`settleFailureChoice`) checks the value, takes
`dead_letters` for `dead_letter`, and keeps the `dead_letters` column in step.
`OnFailure` is in `workflowRuntimeConfigDiffers`, so a change restarts the engine.

## Pause is in-process, and the message is held, not acked

`pkg/engine/halt.go`. A sink write (`writeToSink`, `writeEventToSink`,
`holdRefusal`), a schema validation, a routing miss, or a node failure in the
traversal (`holdUntilAnswered`) calls `hold` when `PausesOnFailure()` (pause and
not dry-run). `hold` takes the one pause slot, records `Halt`, sets engine status
`paused:failure` (`StatusPausedOnFailure`), shuts the gate that
`processMessage` waits on before a new message starts its walk, and waits for a
`Resolution`: retry (optionally with a payload, only when `Halt.Editable`: one
row, whole payload, a message with `SetPayload`) runs the same write or node
again; skip marks `_hermod_skipped_while_paused` and falls through to the park.
A stop while paused returns `errHaltInterrupted` and the message stays unacked,
so it is first on the next start. The stall watchdog stands down while paused.

Why it keeps order: keyed messages of one row share a worker, and nothing new
starts while the gate is shut, so a DELETE behind a failed UPDATE waits
(`TestAPauseKeepsALaterChangeToTheSameRowBehindTheFailedOne`).

## The pause lives on the workflow's record so any process can answer it

`registry.watchHalts` persists each pause with `storage.WorkflowHaltStore`
(`SetWorkflowHalt`, SQL column `workflows.halt` JSON, mongo field `halt`) and
clears it on resume; it also clears a stale one when the workflow starts.
A save never writes `halt` (the SQL/mongo update leaves it, and
`settleFailureChoice` drops it from the body and from version snapshots; export
strips it because it holds a payload). `GET /api/workflows` lists drop the payload
(`withoutHaltPayloads`).

Answering: `POST /api/workflows/{id}/halt/resolve` (Operator, vhost-checked,
audited) with `halt_id`, `action` and an optional `payload` string that must be
JSON. `Registry.ResolveHalt` answers a local engine at once; for a remote worker
it writes `Halt.Decision`, and the worker's sync calls `ApplyHaltDecision`.
Remote workers report the pause through `PUT /api/workflows/{id}/halt`
(`WorkerAPIClient.SetWorkflowHalt`, promoted onto `apiStorage`). A remote
worker's `UpdateWorkflowStatus` is a no-op, so the UI reads "paused" from `halt`
as well as from the status (`flowState`).

UI: `FailureHandlingPanel` ("When a message fails") replaced the Reliability
Policy and Retry & Reconnect boxes; the workflow reconnect field is gone (the
engine never read it; each source has its own, shown with a Change link).
`PausedOnFailureCard` on the flow page: Retry now, Edit and retry, Skip (type
"skip"), Show message. Sinks default to the workflow's retry settings (empty
`max_retries`/`retry_interval`).

Not built yet: a per-workflow "alert me when it pauses" switch and a re-alert
interval. A pause alerts once through the notification channels (WARN).

Related: the RabbitMQ stream source stores its offset only through the
acknowledged prefix (`ackwatermark`), and the dead letter drain replays oldest
first, both for the same ordering reason.

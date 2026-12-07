# The workflow Reliability Policy

The editor's "Reliability Policy" box is now "When a message fails"
(`FailureHandlingPanel.tsx`), and the dead-letter switch is one of three
choices in `on_failure`; see [pause_on_failure](pause_on_failure.md). Dry-Run
moved to the "Where it runs" box. What follows still holds for each setting.

Four settings in the editor's Settings tab (`SidebarDrawer.tsx`, "Reliability
Policy"): **Keep failed messages on the Dead Letters page** (`dead_letters`; it
replaced the Dead Letter Sink picker), **DLQ Alert Threshold**, **Replay dead
letters on startup** (`prioritize_dlq`), **Dry-Run Mode**. They are persisted as
columns on `workflows` and read by `registry_workflow.go` when it builds an
engine. Three of the four did not work; the audit and the fixes are below.

## Dry-run means: read normally, write nowhere, acknowledge nothing

The rule is one sentence and it is load-bearing. `writeToSink` /
`writeBatchToSink` return the `errDryRun` sentinel (`pkg/engine/writer.go`)
*before* every other branch — above the safe-mode divert and above the
failed-validation divert, both of which park a dead letter. It used
to sit below them, so a "dry" run performed real writes against a real
destination.

The sentinel is not a failure and not a delivery:

- `processMessage` returns on it without logging a sink error, which is what
  skips `source.Ack` — the point of the whole change. Acknowledging is what
  advances a replication slot or a polling watermark, so the old behaviour
  (return `nil`, message acked) consumed the source and destroyed exactly the
  data the setting exists to protect.
- the sink writer's flush excludes it from `recordFailure`/`recordSuccess`, so a
  preview cannot trip a circuit breaker on a sink it never called.
- `IncProcessed` still runs. The message did go through the pipeline, and a
  frozen counter would have the stall watchdog read a working dry run as a wedge.

Three consequences that are not obvious:

1. **The stall watchdog stands down for the duration** (`pkg/engine/stall.go`).
   Unacked work that never completes *is* dry-run working; left in, the watchdog
   declares a stall the moment the stream goes quiet and the supervisor restarts
   the engine on a loop.
2. **A resumed message is the one exception.** `DeadLetterOrphanedMessage` writes
   even in dry-run, because a resumed message has no source row left holding it —
   the suspended row is deleted as soon as the resume returns — so declining the
   write destroys it rather than preserving it. Everywhere else, declining
   preserves. `replayLost` in `registry_workflow.go` is the only caller.
3. **A non-CDC source re-reads.** Nothing is acked, so a polling source sees the
   same rows each cycle and a queue source stalls on its prefetch limit. That is
   a loop you switch off, not data loss, and it was the accepted trade for never
   moving the cursor.

The traversal's node-failure log has a dry-run arm too: saying "the message is
lost" would be the opposite of what happened.

## The DLQ threshold is edge-triggered from the engine

Dead-lettering changes no status, and the alert lived inside the registry's
`OnStatusChange` callback — so nothing ever evaluated it. A pipeline parking
every message it received reported "running" and stayed silent.

`recordDeadLetter` (`writer.go`) is now the single counting path — every park
goes through it — and it calls `notifyStatusChange()` on the message that
crosses `Config.DLQThreshold`, exactly once per engine run. Once, deliberately:
the count only climbs, so firing per message past the line would have the
registry write workflow, source and sink status rows to storage for each one.
`notifyOnStatusChange` latches it again with an `atomic.Bool` so later
transitions (a sink flapping) do not re-send.

The count is the engine's own and resets on restart — `NewEngine` builds a fresh
`StatusTracker` and there is no Reset — so the alert says "dead-lettered N since
it started", never "N messages in the DLQ".

## A setting only reaches a running engine if hasConfigChanged says so

`internal/engine/worker/sync.go` is the *only* live-reconfiguration path;
`PUT /api/workflows/{id}` persists and returns without restarting anything. The
comparison used to be Name, VHost, the dead-letter sink and the graph, so every other
engine setting was inert on a running workflow — ticking Dry-Run Mode showed the
badge and changed nothing until an unrelated restart.

`workflowRuntimeConfigDiffers` now owns that comparison and **must stay in step
with the overrides `registry_workflow.go` applies**. Anything listed there and
missing here is a setting that silently does not take effect. Same bug class as
[reachability_tests](reachability_tests.md).

The other direction matters as much: a difference that is not there restarts
every running workflow on every sync (10 s). `GetWorkflowConfig` reports the
workflow *as stored*, so `StartWorkflow` keeps it as `snapshotWorkflow(wf)` — a
copy of the node and edge slices and their config maps — because starting writes
into the nodes (`prepareWorkflowNodes`: a sink's `sequential` flag, prepared
transformation configs). A plain struct copy shared those maps; every sink saved
by the sink form carries `sequential`, so all 181 production workflows restarted
every 10 s and a CDC slot with a backlog never caught up. Anything new that
writes into `wf` during start is safe only because of that snapshot.
Regression tests: `TestStartingAWorkflowKeepsItsSavedConfigAsStored`,
`TestAnUnchangedWorkflowIsNotRestartedOnTheNextSync`.

`configChange` names what differed ("nodes", "edges", "workflow settings",
"source <id>", "sink <id>", "not running in this worker") and the restart log
carries it. `restartStorm` (`restart_storm.go`) counts these restarts per
workflow: 6 in 10 minutes writes one ERROR to the workflow's own log (via
`storage.CreateLog`) and the process log, at most once per window. A sync that
restarts a flow nobody edited is a comparison bug; that line is how it shows.

## A panic on a connector's own goroutine fails that workflow, not the process

The engine recovers on its own goroutines. A connector goroutine (CDC reader,
poller, consumer, backfill, reply sender) is outside them, so it defers
`guard.Recover(where, report)` from `pkg/comm/guard`, and `report` hands the
`*guard.PanicError` to the error path its Read or Write already has: the
source's error channel, or a `guard.Fault` that Read selects on. The engine's
source loop fails the workflow on `guard.IsPanic(err)` rather than reconnecting
(`failOnConnectorPanic`), and the registry logs "Workflow failed" and restarts
it. A maintenance sweep (txgroup reaper) logs and goes on instead. The
shared-slot hub stops on a reader panic, since reading on would let later acks
confirm the slot past the lost change; `hubRegistry.join` replaces a failed hub.
A new connector goroutine needs the same guard. The buffer-to-sink loop fails
the workflow on a panic too (`failOnPanic`), as the source loop always did.

## Dead letters are Hermod's own store, not a sink the user picks

There is no dead-letter sink setting any more. With `dead_letters` on,
`registry.deadLetterQueue` hands the engine a `deadLetterSink`
(`internal/engine/registry/dead_letter_store.go`) whose `Write` is a synchronous
`PutDeadLetter`: the engine acknowledges the source only after the park, so a
store that refuses is a failed park and the message stays on its source. Off,
there is no dead-letter sink and a failed message is never acknowledged.

The old design picked a sink that was *also* a source so `PrioritizeDLQ` and
`POST /workflows/{id}/drain` could read it back through `Engine.DrainDLQ`; a
message replayed or discarded on the page stayed in that sink and a later drain
sent it again. Now both replay from the store (`dead_letter_drain.go`): one at a
time, from the failing node, settling each delivered one, stopping after 5
failures in a row, guarded per dead letter by `replayingDeadLetters` so the
page's Replay and a drain never deliver one twice. A drain replays oldest
first (`OldestFirst`), so changes to one record arrive in the order made. `PurgeDeadLetters` removes
only settled letters, because a waiting one has no other copy.

Legacy `dead_letter_sink_id` is read as on: `Workflow.UnmarshalJSON`, the SQL
read (`dead_letters OR dead_letter_sink_id <> ''`, and every write clears the
old column) and the mongo decode. Old sink contents are left untouched.

Repeated failures of one record are one dead letter with a failure count, and
a record that gets through on a later re-send closes its dead letter as
`delivered`; see [dead_letter_grouping](dead_letter_grouping.md).

## Notification tests must call notifyOnStatusChange

`TestAlertingOnStatusChange` and `TestDLQThresholdAlerting` used to define a
closure in the test body that re-implemented the registry's logic — one even said
so: "Simulation function (replicates Registry's SetOnStatusChange logic)" — and
asserted on itself. They passed while the real callback never evaluated the
threshold. The decision body is extracted as `Registry.notifyOnStatusChange` so a
test has to come through the same code the engine calls.

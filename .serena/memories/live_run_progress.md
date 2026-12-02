# Live run progress on a scheduled flow

Why: a cron flow's steps take milliseconds, and the status frame (every 5 s,
~1 s while watched) carries lifetime counters, so the canvas looked idle while
a run went through. The engine now records one run's progress and the view
draws that run instead of rates.

## Engine

- `pkg/engine/telemetry/run_progress.go`: `RunTracker` (one per engine, on
  `StatusTracker.Runs()` / `Engine.Runs()`), `RunRecorder`, `RunProgress`.
  `Begin` returns nil while a run is recorded or within `MinRunGap` (1 s) of the
  last start, so a streaming flow records at most one run a second. Every
  recorder method is nil-safe: a nil recorder costs one nil check per step.
- `Snapshot()` is a copy; `Engine.GetStatus` puts it on `StatusUpdate.Run`
  (`json:"run"`). It rides the existing status frame, so the worker relay
  forwards it with no change.
- Wiring: `setupWorkflowRouter` (registry_workflow.go) begins per message and
  finishes in a defer (`interrupted` when traversal was interrupted). Traversal
  (`traversal.Traversal.Run`) records `StepStarted`/`StepDone` in `runNode`,
  `Crossed(edgeID, n)` in `handleResults`, `Skipped` in `pruneBranch`; the
  recorder is copied to fan-out children in `walkFrom` and reset in `Release`.
- `Skipped` never overrides a step the run reached. `typical_ms` is an EWMA
  (0.3) of finished runs. Errors are cut to the first line, 300 bytes.
- The last run lives in memory only: traces are often off (`TraceSampleRate` 0).

## Schedule API

`GET /api/workflows/{id}/schedule` (`internal/executions/transport/http/schedule.go`):
each cron source's next two runs (`cron.NextRuns`) and `last_success_at`
(`cron.StateLastSuccess`), plus the server's `now` so the UI corrects clock skew.
In `internal/api/testdata/routes.golden`.

## UI (`ui/src/pages/workflows/WorkflowEditor/live/`)

- `runProgress.ts`: pure view logic (`stepRunView`, `edgeRunState`,
  `runCounts`, `runAt` for Replay, `runTakingLong`). Tested in
  `liveRunProgress.test.ts`; components in `liveRunCanvas.test.tsx`.
- Store: `liveRun` (feed), `shownRun` (what is drawn; the replayed moment during
  Replay), `runView`, `runFollow`, `runReplay`.
- `runView` is set only by `WorkflowDetailPage` from `useFlowSchedule` (a cron
  source exists). The editor and streaming flows keep counters and rates.
- `RunStrip` replaces `LiveNote` on a scheduled flow: running (progress bar,
  Follow, Open run) / between runs (countdown to next run, last run summary or
  failure with Show where, Replay last run). `RunPanel` (desktop aside) and
  `RunSheet` (phone) list steps on one time axis.
- Step cards (`nodes/stepRun.tsx`) carry `data-run` and a badge; lines
  (`LiveEdge`) carry `data-run` and a "N records" chip, with a comet on the line
  into the working step. Styles are in `index.css`, with reduced-motion rules.
- Follow wins over the canvas's opening placement, else a phone scrolls the
  working step off screen as soon as cards are measured.

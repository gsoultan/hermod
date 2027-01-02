# Browser Robot step (`browser_robot`)

`internal/engine/registry/nodes/browser` (the node) on `pkg/browser` (a small DevTools client of our own, no
new dependency). User docs: `docs/browser-robots.md`. Form `configs/browser-robot/`, run view and pictures
`components/workflow/RobotRun/`.

- **Two outputs, `done` and `rejected`.** An unlabelled edge takes both, so the canvas handle ids must be these.
- **Approval = start again.** A held run keeps no browser. Approving opens a clean one, repeats the steps and
  submits. `config.print` fingerprints what the robot does; a changed step refuses the old approval. In steps mode one
  approval covers every later submit, and `pending.then` lists them.
- **After `r.sent` a failure is `hermod.OutcomeUnknown`**, so no retry can submit twice.
- **A selector never takes `{{}}`**: a record must not choose what is clicked. `steps` is the one config key
  `withExpandedConfig` leaves alone; the node resolves it and learns each secret for `scrubber`.
- **Names come from the page, selectors from the workflow**, so steps mode shows both: `Click "Save" (#save)`.
- **Goal mode holds writes by request method**, not by what the model says (`HoldWrites`, sockets off). Sign-in steps
  run before the model and may not be marked submit.
- **Two guards on hosts**: request interception in the session, and `gate.go`, a loopback proxy for a browser we
  start. With `HERMOD_BROWSER_URL` there is only the first; the docs ask for a restricted network.
- `HERMOD_BROWSER_*` is server environment only, never node config: it names a program to run.
- **Pictures** travel on the context (`hermod.AddStepPicture`, same slot as the step wait), are stored in
  `message_trace_steps.pictures`, and are only returned for a single run. Never put one in the record.
- **A preview opens no browser** and calls no model, so the robot stays out of `CALLS_AI` in `ui/src/lib/aiCost.ts`.
- Its kind has no `ai_` prefix, so anything that finds AI steps by that prefix must name it, for goal mode only:
  `aiconnection.callsModel` (residency and saved connection checks, "used by"). It keeps no answers (`cacheable={false}`).
- `goalRun.ask` calls `usage.Count` itself; without it a run's cost leaves the robot out.
- The run report has the outline of an agent transcript; `findTranscripts` leaves `browser_robot_run` out.
- A typed password in a `fill` step moves to a `WF_…` secret (`nodeclean.rewriteSteps`, `TypesPassword`; the
  recording import mirrors it in `robotSteps.ts` and drops the value).

Tests: `pkg/browser` starts a real Chrome and skips under `-short`; CI runs it with `HERMOD_TEST_BROWSER=required`.
As root use a wrapper that adds `--no-sandbox`. `browser_robot_reachability_test.go` goes from storage to sink.

Found on the way, all fixed: `ListApprovals` counted pages from 0 (every list is 1-based), `ResumeApproval` set no
vhost so later secrets were empty and its steps were not traced, and first-run setup gave the registry no log storage.

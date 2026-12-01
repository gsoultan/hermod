# Activity › Errors: failures grouped per flow, step and cause

Asked Dec 2026: "do we need to go through the workflows one by one to see the
errors?" A failure used to reach only that flow's log, runs and dead letters.
Now every failure is a *problem*: one row per workflow × step (node or sink) ×
cause, counted.

## Path of a failure

- `pkg/engine/failure.go`: `Engine.ReportFailure(Failure)` → the observer set
  with `SetFailureObserver`. Called from the sink-write failure paths
  (`writer.go`), validation (`runner.go`, `NodeID: "validator"`) and node
  failures (`registry/traversal`). It drops the message reference before
  calling out (messages are pooled).
- `internal/engine/registry/workflow_errors.go` + `failure_book.go`: the
  observer only takes a lock and updates an in-memory map; `runFailureBook`
  flushes every 5 s to `storage.WorkflowErrorStore`, puts a batch back when the
  write fails, purges after 30 days, and decides alerts.
- Stopped flows: `status_write_gate.go` calls `recordWorkflowStopped` once per
  change into an "error" status. Kind `stopped`, no new alert (the existing
  Workflow Error alert covers it).

## Identity and merge

`storage.WorkflowErrorID(wf, node, sink, causeKey)`; `ErrorCauseKey` is
`diagnosis:<kind>` when diagnosed, otherwise the error text with quoted
strings, hex/UUIDs and digits masked. `MergeWorkflowError`: a failure after
`FixedAt` reopens it as a new incident (count reset). Optional store
interface, checked by type assertion; SQL and MongoDB implement it. Adding the
table changed the SQL schema fingerprint (version stays 2: additive).

## Alerts

`notification.Service.FailureAlerts` reads `failure_alerts_off` /
`recovery_alerts_off` (stored as *off* so a missing value means on). Per
problem: "<flow> is failing" at most every 15 min, "<flow> recovered" after
15 quiet min. Recovery state is in memory per worker. Link is
`base_url + /activity?tab=errors&error=<id>` when a base URL is set.

## API and UI

`GET /api/workflow-errors?vhost=&status=open|all&days=1..30&workflow_id=`,
`POST /api/workflow-errors/{id}/fix` (editors; another vhost's id is 404),
in `internal/workflowerrors/transport/http`. UI: `lib/workflowErrors.ts`
(states, summary, Home line), `pages/monitoring/WorkflowErrorsPage.tsx`,
Errors is the first `activityTabs` entry, Activity sidebar badge in
`Layout.tsx`, Home row + top 3 in `homeModel.attentionItems`/`topProblems`
(a stopped flow not yet in Errors keeps its own row). `?run=` on
`/workflows/{id}?tab=runs` preselects a run.

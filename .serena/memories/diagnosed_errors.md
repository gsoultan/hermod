# Diagnosed step errors (`hermod.Diagnosis`)

A failed step can carry a laid-out diagnosis beside its error text: `hermod.Diagnosed{Err, Diagnosis}`
(root `diagnosis.go`), found anywhere in the chain with `hermod.DiagnosisOf(err)`. Its `Error()` is the
wrapped error's, so logs and string asserts are unchanged.

- Shape: `Kind` (slow_query / lock_wait / no_answer / connection_lost), `Headline`, `Summary`, `Facts` (chips, state
  ok/warn/err; `Value` is the full phrase shown), `Steps` (kind edit_query / create_index /
  raise_time_limit / end_lock / check_database / note; `Best`, `Alternative`, `Findings` =
  `hermod.PlanFinding`), `Details` (figures under "Technical details"). Never query text or row values.
- Producers today: DB Lookup timeouts, and a lookup's lost connection (`lookup/conn_lost.go`; see
  [`registry_sql_pool.md`](registry_sql_pool.md)). `lookupTimeoutError` wraps `slowLookup.headline` in
  `Diagnosed` with `slowLookup.diagnosis` (`pkg/comm/transformer/lookup/diagnosis.go`). The planner
  (`SlowLookupPlanner`) returns `SlowLookupPlan{Verdict, Findings, Locked}`; the registry maps
  `queryplan.Finding` (which now has `Expr`, `Defeats`) and drops severity ok.
- wrapped_column findings become two steps: "Compare the plain columns" (Best) and the matching
  expression indexes (Alternative), then "Raise the time limit" last.
- Transport: `TraceStep.Diagnosis` (engine `recordTraceStepAt` and `manualRun.record` set it from the
  error) → SQL column `message_trace_steps.diagnosis` (JSON, nullable; schema fingerprint bumped,
  version not) / documents `diagnosis` → `executions.Step.Diagnosis`. Dead letters: the engine puts it
  on the parked message as metadata `hermod.DiagnosisMetadataKey` (`_hermod_diagnosis`, JSON); the
  dead-letter API moves it out of `metadata` into `row.diagnosis`; replay strips it with the failure marks.
- UI: `components/diagnosis/DiagnosisCard.tsx` (types `lib/diagnosis.ts`), used by ExecutionDetail,
  JourneyStep and the dead letters drawer; list rows show headline + `diagnosisHint`. Editor links are
  plain hrefs (`/workflows/{id}/edit`) so the card renders without a router.
- A preview (Simulate / step test) gets no diagnosis: the pool check is skipped in the sandbox.
- Tests: `diagnosis_test.go`, lookup `db_lookup_diagnosis_test.go`, storage `trace_step_diagnosis_test.go`
  (sql, pebble), engine `trace_step_diagnosis_test.go`, `dead_letter_diagnosis_test.go` (engine, http),
  UI `diagnosisCard.test.tsx` + cases in executions, journeyStep and deadLettersPage tests.

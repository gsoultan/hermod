# Average latency: what it measures and how it is shown

## What the number is

`processMessage` (`pkg/engine/runner.go`) times each message with
`Engine.startClock` / `Engine.processingTime` (`pkg/engine/processing_time.go`)
and feeds that to `StatusTracker.UpdateLatency`, a moving average weighted 1/10
per message (`pkg/engine/telemetry/status.go`), to the Prometheus
`ProcessingLatency` histogram, and to `DetectAnomaly`. The dashboard's
`avg_latency_ms` is the mean of those per-workflow averages over the running
engines that report one (`aggregateEngineTelemetry`,
`internal/engine/registry/dashboard_stats.go`). So it is the time per message,
across workflows; it is not a sum over steps.

**Time paused on a failure is left out (fixed 2026-12-11).** `hold`
(`pkg/engine/halt.go`) starts and ends `Engine.pauses` (`pauseClock`,
`pkg/engine/pause_clock.go`) around the wait for Retry/Skip; `processingTime`
subtracts the paused time that fell inside the message's window, including a
pause still going on, and never returns below zero. Before, one message held
for ~47 minutes moved a flow's average to ~4.7 minutes, and because the
average only moves when messages arrive, a quiet flow kept showing it: Home
read "Average latency 282,188 ms" for a webhook flow whose messages take
milliseconds. `TestProcessingTimeLeavesOutTimeSpentPausedOnAFailure`.

The average still does not decay with time: a quiet flow shows its last value.

## How it is shown

`latencyParts` / `formatLatency` (`ui/src/utils/metricFormat.ts`) pick the unit
by size: ms under a second (one decimal under 10 ms), s under a minute, then
min, h, d with one decimal. Zero or non-finite is no reading (`—`). Used by
Home's At a glance tile (`AtAGlance.tsx`, note "per message"), the Tuning tab
(`TuningMetrics.tsx`, which keeps µs under a millisecond), and past a second by
the proposal before/after table and the ML monitoring log. Step durations in a
trace (`JourneyStep.tsx`, the editor's trace modal) use `formatDuration` from
`ui/src/lib/executions.ts` ("4m 42s"), where zero is a real reading.

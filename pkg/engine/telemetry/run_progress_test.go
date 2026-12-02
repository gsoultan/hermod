// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package telemetry

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 2, 1, 30, 0, 0, time.UTC)

// A scheduled run's steps take milliseconds, so a status frame every second
// never saw one busy and the canvas looked idle while it ran. The run record
// is what a frame carries instead: every step's state and time, kept for the
// whole run.
func TestRunTrackerRecordsEveryStepOfARun(t *testing.T) {
	var rt RunTracker
	rec := rt.Begin("msg-1", t0)
	if rec == nil {
		t.Fatal("Begin with no run in progress must start one")
	}
	rec.StepDone("src", t0, 0, nil, 1)
	rec.Crossed("e1", 1)
	rec.StepStarted("lookup", t0.Add(time.Millisecond))

	got := rt.Snapshot()
	if got == nil || got.RunID != "msg-1" || got.Status != RunRunning {
		t.Fatalf("snapshot during the run = %+v, want msg-1 running", got)
	}
	if got.Steps["lookup"].State != StepRunning {
		t.Fatalf("lookup = %+v, want running", got.Steps["lookup"])
	}
	if got.Steps["src"].State != StepDone {
		t.Fatalf("src = %+v, want done", got.Steps["src"])
	}
	if got.Edges["e1"] != 1 {
		t.Fatalf("edge e1 = %d, want 1 record crossed", got.Edges["e1"])
	}

	rec.StepDone("lookup", t0.Add(85*time.Millisecond), 84*time.Millisecond, nil, 1)
	rec.Finish(t0.Add(14200*time.Millisecond), false)

	got = rt.Snapshot()
	if got.Status != RunSucceeded || got.FinishedAt != t0.Add(14200*time.Millisecond).UnixMilli() {
		t.Fatalf("finished run = %+v, want succeeded at 14.2s", got)
	}
	if s := got.Steps["lookup"]; s.State != StepDone || s.DurationMs != 84 || s.StartedAt != t0.Add(time.Millisecond).UnixMilli() {
		t.Fatalf("lookup = %+v, want done, 84 ms, started at +1ms", s)
	}
}

// A run in which any step failed is a failed run, and the step says why.
func TestRunTrackerAFailedStepFailsTheRun(t *testing.T) {
	var rt RunTracker
	rec := rt.Begin("msg-1", t0)
	rec.StepStarted("exec", t0)
	rec.StepDone("exec", t0.Add(2*time.Second), 2*time.Second, errors.New("deadlock detected"), 0)
	rec.Finish(t0.Add(3*time.Second), false)

	got := rt.Snapshot()
	if got.Status != RunFailed {
		t.Fatalf("status = %q, want failed", got.Status)
	}
	if s := got.Steps["exec"]; s.State != StepFailed || s.Error != "deadlock detected" {
		t.Fatalf("exec = %+v, want failed with its error", s)
	}
}

// A step that emitted nothing dropped the message on purpose (a filter), and
// a step behind a branch not taken never runs. Neither is a failure.
func TestRunTrackerFilteredAndSkippedSteps(t *testing.T) {
	var rt RunTracker
	rec := rt.Begin("msg-1", t0)
	rec.StepDone("filter", t0, time.Millisecond, nil, 0)
	rec.Skipped("exec")
	rec.Finish(t0.Add(time.Second), false)

	got := rt.Snapshot()
	if got.Steps["filter"].State != StepFiltered {
		t.Fatalf("filter = %+v, want filtered", got.Steps["filter"])
	}
	if got.Steps["exec"].State != StepSkipped {
		t.Fatalf("exec = %+v, want skipped", got.Steps["exec"])
	}
	if got.Status != RunSucceeded {
		t.Fatalf("status = %q, want succeeded", got.Status)
	}
}

// A node pruned on one branch can still be reached by another. Being skipped
// must never hide that it ran.
func TestRunTrackerSkippedNeverHidesAStepThatRan(t *testing.T) {
	var rt RunTracker
	rec := rt.Begin("msg-1", t0)
	rec.StepStarted("join", t0)
	rec.StepDone("join", t0, time.Millisecond, nil, 1)
	rec.Skipped("join")

	if s := rt.Snapshot().Steps["join"]; s.State != StepDone {
		t.Fatalf("join = %+v, want done", s)
	}
}

// One run at a time is followed. A message that arrives while one is in
// progress (a streaming source) is not recorded, so it costs nothing.
func TestRunTrackerFollowsOneRunAtATime(t *testing.T) {
	var rt RunTracker
	first := rt.Begin("msg-1", t0)
	if second := rt.Begin("msg-2", t0.Add(10*time.Millisecond)); second != nil {
		t.Fatal("a second run while one is in progress must not be recorded")
	}
	first.Finish(t0.Add(20*time.Millisecond), false)

	// Straight after, a busy stream would record every message. Runs are
	// recorded at most once per MinRunGap.
	if again := rt.Begin("msg-3", t0.Add(30*time.Millisecond)); again != nil {
		t.Fatal("a run starting within MinRunGap of the last must not be recorded")
	}
	if next := rt.Begin("msg-4", t0.Add(MinRunGap)); next == nil {
		t.Fatal("a run starting MinRunGap after the last must be recorded")
	}
}

// The last finished run stays readable until the next one starts: between
// runs of a schedule it is what the canvas shows.
func TestRunTrackerKeepsTheLastRunAndHowLongRunsUsuallyTake(t *testing.T) {
	var rt RunTracker
	for i, d := range []time.Duration{10 * time.Second, 20 * time.Second} {
		start := t0.Add(time.Duration(i) * time.Minute)
		rec := rt.Begin("run", start)
		rec.Finish(start.Add(d), false)
	}
	got := rt.Snapshot()
	if got.Status != RunSucceeded || got.DurationMs() != 20_000 {
		t.Fatalf("last run = %+v, want the 20s one", got)
	}
	if got.TypicalMs < 10_000 || got.TypicalMs > 20_000 {
		t.Fatalf("typical = %d ms, want between the two runs", got.TypicalMs)
	}
}

// A stop cuts a run off; the source keeps the message, so it is neither a
// success nor a failure.
func TestRunTrackerInterruptedRun(t *testing.T) {
	var rt RunTracker
	rec := rt.Begin("msg-1", t0)
	rec.Finish(t0.Add(time.Second), true)
	if got := rt.Snapshot(); got.Status != RunInterrupted {
		t.Fatalf("status = %q, want interrupted", got.Status)
	}
}

// The snapshot goes out on every status frame while the run goes on being
// written. It must be a copy, never the maps the recorder writes.
func TestRunTrackerSnapshotIsACopy(t *testing.T) {
	var rt RunTracker
	rec := rt.Begin("msg-1", t0)
	rec.StepStarted("a", t0)
	snap := rt.Snapshot()
	rec.StepDone("a", t0, time.Millisecond, nil, 1)
	rec.Crossed("e", 1)
	if snap.Steps["a"].State != StepRunning || len(snap.Edges) != 0 {
		t.Fatalf("snapshot changed after it was taken: %+v", snap)
	}
}

// A nil recorder is what an unrecorded message carries, and every call on it
// must be a no-op.
func TestRunRecorderNilIsANoOp(t *testing.T) {
	var rec *RunRecorder
	rec.StepStarted("a", t0)
	rec.StepDone("a", t0, 0, nil, 1)
	rec.Skipped("a")
	rec.Crossed("e", 1)
	rec.Finish(t0, false)
}

// An error message can be long (a driver dumps the statement); the frame
// carries its first line, bounded.
func TestRunTrackerBoundsTheErrorText(t *testing.T) {
	var rt RunTracker
	rec := rt.Begin("msg-1", t0)
	rec.StepDone("x", t0, 0, errors.New(strings.Repeat("a", 2000)+"\nsecond line"), 0)
	if e := rt.Snapshot().Steps["x"].Error; len(e) > maxRunStepError+len("…") || strings.Contains(e, "\n") {
		t.Fatalf("error not bounded to one short line: %d bytes", len(e))
	}
}

// Steps of one run run concurrently after a fan-out.
func TestRunTrackerConcurrentSteps(t *testing.T) {
	var rt RunTracker
	rec := rt.Begin("msg-1", t0)
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Go(func() {
			id := string(rune('a' + i%26))
			rec.StepStarted(id, t0)
			rec.Crossed(id, 1)
			rec.StepDone(id, t0, time.Millisecond, nil, 1)
			_ = rt.Snapshot()
		})
	}
	wg.Wait()
	rec.Finish(t0.Add(time.Second), false)
	got := rt.Snapshot()
	if got.Steps["a"].Count != 2 {
		t.Fatalf("step a ran %d times, want 2", got.Steps["a"].Count)
	}
}

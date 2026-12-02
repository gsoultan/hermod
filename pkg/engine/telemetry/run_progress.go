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
	"maps"
	"strings"
	"sync"
	"time"
)

// The states of a run.
const (
	RunRunning     = "running"
	RunSucceeded   = "succeeded"
	RunFailed      = "failed"
	RunInterrupted = "interrupted"
)

// The states of a step within one run.
const (
	StepRunning  = "running"
	StepDone     = "done"
	StepFailed   = "failed"
	StepFiltered = "filtered"
	StepSkipped  = "skipped"
)

// MinRunGap is the least time between the starts of two recorded runs. A
// schedule fires minutes apart and is recorded every time; a busy stream
// would otherwise record every message, which nobody can read at that pace
// and which would cost a map per message.
const MinRunGap = time.Second

// maxRunStepError bounds the error a step carries on every status frame.
const maxRunStepError = 300

// typicalWeight is how much the latest run moves the typical run time.
const typicalWeight = 0.3

// RunStep is what one step did in a run.
type RunStep struct {
	State string `json:"state"`
	// StartedAt is when the step began, in Unix milliseconds.
	StartedAt int64 `json:"started_at,omitempty"`
	// DurationMs is how long it took; 0 while it runs.
	DurationMs int64 `json:"duration_ms"`
	// Count is how many times it ran in this run: more than one past a fan-out.
	Count int `json:"count,omitempty"`
	// Error is the first line of why it failed.
	Error string `json:"error,omitempty"`
}

// RunProgress is one run of a workflow as the canvas draws it: the state of
// every step it reached, how many records crossed each line, and how it ended.
//
// A status frame used to carry only lifetime counters and per-second rates. A
// scheduled run whose steps take milliseconds finished between two frames, so
// the canvas showed "1 processed" and "0/s" and nothing looked to happen.
type RunProgress struct {
	RunID string `json:"run_id"`
	// StartedAt and FinishedAt are Unix milliseconds; FinishedAt is 0 while
	// the run goes on.
	StartedAt  int64  `json:"started_at"`
	FinishedAt int64  `json:"finished_at,omitempty"`
	Status     string `json:"status"`
	// Steps is keyed by node ID. A node absent from it was not reached.
	Steps map[string]RunStep `json:"steps"`
	// Edges counts the records that crossed each line, keyed by canvas edge ID.
	Edges map[string]int64 `json:"edges,omitempty"`
	// TypicalMs is how long a run of this workflow usually takes, from the
	// runs before this one; 0 before the first has finished.
	TypicalMs int64 `json:"typical_ms,omitempty"`
}

// DurationMs is how long a finished run took; 0 while it runs.
func (p *RunProgress) DurationMs() int64 {
	if p == nil || p.FinishedAt == 0 {
		return 0
	}
	return p.FinishedAt - p.StartedAt
}

// RunTracker follows a workflow's runs one at a time. The zero value is ready
// to use and safe for concurrent use.
type RunTracker struct {
	mu      sync.Mutex
	current *RunRecorder // the run in progress, or the last one
	active  bool
	typical float64 // ms, moving average of finished runs
}

// RunRecorder records one run. A nil *RunRecorder records nothing, which is
// what a message that is not being followed carries.
type RunRecorder struct {
	tracker *RunTracker
	mu      sync.Mutex
	p       RunProgress
	failed  bool
}

// Begin starts recording the run of message runID, or returns nil when a run
// is already in progress or the last one started less than MinRunGap ago.
func (rt *RunTracker) Begin(runID string, now time.Time) *RunRecorder {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.active {
		return nil
	}
	if last := rt.current; last != nil && now.Sub(time.UnixMilli(last.startedAt())) < MinRunGap {
		return nil
	}
	rec := &RunRecorder{tracker: rt, p: RunProgress{
		RunID:     runID,
		StartedAt: now.UnixMilli(),
		Status:    RunRunning,
		Steps:     make(map[string]RunStep),
		TypicalMs: int64(rt.typical),
	}}
	rt.current = rec
	rt.active = true
	return rec
}

// Snapshot returns a copy of the run in progress, or of the last one; nil
// before any run.
func (rt *RunTracker) Snapshot() *RunProgress {
	rt.mu.Lock()
	rec := rt.current
	rt.mu.Unlock()
	if rec == nil {
		return nil
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	out := rec.p
	out.Steps = maps.Clone(rec.p.Steps)
	out.Edges = maps.Clone(rec.p.Edges)
	return &out
}

func (r *RunRecorder) startedAt() int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.p.StartedAt
}

// StepStarted records node beginning work at now.
func (r *RunRecorder) StepStarted(node string, now time.Time) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.p.Steps[node]
	s.State = StepRunning
	if s.StartedAt == 0 {
		s.StartedAt = now.UnixMilli()
	}
	r.p.Steps[node] = s
}

// StepDone records node finishing at now after d. A step that failed carries
// its error; one that emitted nothing filtered the message.
func (r *RunRecorder) StepDone(node string, now time.Time, d time.Duration, err error, emitted int) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.p.Steps[node]
	if s.StartedAt == 0 {
		s.StartedAt = now.Add(-d).UnixMilli()
	}
	s.Count++
	s.DurationMs += d.Milliseconds()
	switch {
	case err != nil:
		s.State = StepFailed
		s.Error = firstLine(err.Error())
		r.failed = true
	case s.State == StepFailed:
		// A later pass past a fan-out does not undo an earlier failure.
	case emitted == 0:
		s.State = StepFiltered
	default:
		s.State = StepDone
	}
	r.p.Steps[node] = s
}

// Skipped records that node will not run: every line into it was pruned. A
// node another branch reaches anyway keeps what it did.
func (r *RunRecorder) Skipped(node string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, reached := r.p.Steps[node]; reached {
		return
	}
	r.p.Steps[node] = RunStep{State: StepSkipped}
}

// Crossed records n records sent along the canvas edge edgeID.
func (r *RunRecorder) Crossed(edgeID string, n int) {
	if r == nil || edgeID == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.p.Edges == nil {
		r.p.Edges = make(map[string]int64)
	}
	r.p.Edges[edgeID] += int64(n)
}

// Finish ends the run at now. An interrupted run was cut off by a stop and
// will run again.
func (r *RunRecorder) Finish(now time.Time, interrupted bool) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.p.FinishedAt = now.UnixMilli()
	switch {
	case interrupted:
		r.p.Status = RunInterrupted
	case r.failed:
		r.p.Status = RunFailed
	default:
		r.p.Status = RunSucceeded
	}
	took := float64(r.p.FinishedAt - r.p.StartedAt)
	r.mu.Unlock()

	rt := r.tracker
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.current == r {
		rt.active = false
	}
	if interrupted {
		return
	}
	if rt.typical == 0 {
		rt.typical = took
	} else {
		rt.typical += typicalWeight * (took - rt.typical)
	}
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > maxRunStepError {
		s = strings.ToValidUTF8(s[:maxRunStepError], "") + "…"
	}
	return strings.TrimSpace(s)
}

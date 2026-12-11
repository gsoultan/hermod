// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package registry

// An allocation budget for a real workflow.
//
// Twice now a single log line has quietly cost a third of everything the
// pipeline allocated, because Go evaluates a call's arguments whatever the
// logger then does with them, and in both cases the argument marshalled the
// message. Neither was visible in a test, a lint, or a review — only in an
// allocation profile somebody happened to take.
//
// This is the thing that would have caught them. It budgets *allocations*, not
// time: across three separate measurement sessions the allocation counts held
// within 0-2% while throughput swung 5-56% with machine load, so a time-based
// gate on shared CI hardware would be a flake generator and this is not.
//
// It is deliberately coarse. The point is to catch a regression that doubles
// the cost, not to police a 5% drift.

import (
	"runtime"
	"testing"

	"github.com/gsoultan/hermod/pkg/infra/tracing"
)

// budgetHeadroom is how far over the recorded figure a run may go before this
// fails. Wide enough that ordinary noise and small honest changes pass; far
// too tight for a whole-message marshal to sneak back in.
const budgetHeadroom = 1.25

type allocBudget struct {
	cols int
	// perMessage is the measured allocations per message at the time of
	// writing. Update it together with the change that moves it, and say in
	// the commit message why it moved.
	perMessage float64
}

// Measured 2026-09-19 on Apple M5 Pro, go1.27.1, from BenchmarkWorkflowThroughput.
//
// These are lower than the figures first recorded here (116/158/326) for two
// different reasons, and only one of them is a speedup: the source fixture
// stopped formatting column names and values per message, which was harness
// noise inflating every figure, and the per-message tracing spans stopped
// building attributes for a span nobody records.
//
// Re-measured 2026-10-10 on linux/amd64, go1.27.0 (the old figures reproduced
// there as 60.5/72.4/120.4): 48.5/60.4/108.4. The read loop stopped publishing
// a full status update per message (setSourceStatusOnChange), which was ~12
// allocations a message and grew with the number of nodes once per-node
// telemetry populated the maps it copies.
//
// Re-measured 2026-11-13 on linux/amd64, go1.27.4: 34.5/46.3/94.4. Main had
// drifted to 58.5/70.3/118.6, inside the old headroom. Four costs that did no
// work were removed: trace propagation for messages nobody traces, the
// registry put on the context per node, condition lists rebuilt per message,
// and node settings re-boxed by the secret expander when nothing changed.
//
// Re-measured 2026-12-11 on linux/amd64, go1.27.4: 34.5/46.3/94.3. Main had
// drifted to 42.5/54.4/102.5, inside the headroom again. Most of it came with
// per-sink bundling, which built a goroutine, an error channel and slices per
// event even for one sink; one sink is now written inline. The source loop
// also stopped copying every sink's status to read the engine's.
var workflowAllocBudgets = []allocBudget{
	{cols: 8, perMessage: 35},
	{cols: 32, perMessage: 47},
	{cols: 128, perMessage: 95},
}

func TestWorkflowAllocationBudget(t *testing.T) {
	if testing.Short() {
		t.Skip("drives 20k messages through a real workflow per case; runs in the non-short CI job")
	}

	const messages = 20_000

	// A TracerProvider installed by an earlier test in this binary would make
	// this figure meaningless: span creation is gated on there being one, so
	// the measurement would include spans a production default never builds.
	// Loud rather than silent, because test order is not something this file
	// controls.
	if tracing.Installed() {
		t.Skip("a TracerProvider is installed in this process, so the per-message figure would " +
			"include spans the default configuration never creates; run this test on its own")
	}

	for _, b := range workflowAllocBudgets {
		t.Run(columnsName(b.cols), func(t *testing.T) {
			got := allocationsPerMessage(t, messages, b.cols)
			limit := b.perMessage * budgetHeadroom

			t.Logf("%.1f allocations per message (recorded %.0f, limit %.0f)", got, b.perMessage, limit)

			if got > limit {
				t.Errorf(`%.1f allocations per message at %d columns; the budget is %.0f (+%.0f%% headroom over the recorded %.0f).

Something on the per-message path started allocating. The usual cause is a value
built for a consumer that then discards it -- a log line whose arguments are
evaluated whatever the level does with them is how this happened twice before.

To find it:
  go test ./internal/engine/registry -bench='BenchmarkWorkflowThroughput/cols=%d' \
    -benchtime=1x -run='^$' -memprofile=/tmp/mem.prof -o /tmp/wf.test
  go tool pprof -sample_index=alloc_objects -top /tmp/wf.test /tmp/mem.prof

Use -list='<func>' on the top entries; the -top view names the allocator, not
the caller, which is rarely the useful answer.

If the increase is deliberate, move the perMessage figure in
workflowAllocBudgets to what you measured and say why in the commit message.`,
					got, b.cols, limit, (budgetHeadroom-1)*100, b.perMessage, b.cols)
			}
		})
	}
}

// allocationsPerMessage runs one full workflow and reports how many heap
// allocations it took per message.
//
// It counts process-wide mallocs rather than using testing.AllocsPerRun,
// because the work happens across the engine's goroutines and not on the
// caller's. That makes the figure inclusive of everything the pipeline does,
// which is the point.
func allocationsPerMessage(t *testing.T, messages, cols int) float64 {
	t.Helper()

	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)

	runWorkflowOnce(t, messages, cols, 0)

	runtime.ReadMemStats(&after)
	return float64(after.Mallocs-before.Mallocs) / float64(messages)
}

func columnsName(cols int) string {
	switch cols {
	case 8:
		return "cols=8"
	case 32:
		return "cols=32"
	case 128:
		return "cols=128"
	}
	return "cols=?"
}

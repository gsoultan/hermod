// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package hermod_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
)

// A step that waited for a connection used to leave nothing behind but a
// longer duration: the Runs view could not say that it had waited, or behind
// whom. The wait is now collected on the step's context and read back by
// whatever records the step.
func TestStepWaitCollectsWhatTheStepWaitedBehind(t *testing.T) {
	ctx := hermod.WithStepWait(t.Context())
	holders := []hermod.Holder{{WorkflowID: "wf-report", NodeID: "n3", Kind: "SQL step", Running: 7 * time.Minute}}
	busy := &hermod.Busy{Err: errors.New("no connection free"), Holders: holders}

	hermod.AddStepWait(ctx, 2*time.Second, fmt.Errorf("lookup: %w", busy))
	hermod.AddStepWait(ctx, 3*time.Second, &hermod.Busy{Err: errors.New("later answer")})

	got := hermod.StepWaitFrom(ctx)
	if got == nil {
		t.Fatal("StepWaitFrom = nil after two waits")
	}
	if got.For != 5*time.Second {
		t.Errorf("For = %s, want the two waits added: 5s", got.For)
	}
	if got.Reason != "lookup: no connection free" {
		t.Errorf("Reason = %q, want the first busy answer", got.Reason)
	}
	if !reflect.DeepEqual(got.Holders, holders) {
		t.Errorf("Holders = %+v, want %+v", got.Holders, holders)
	}
}

func TestStepWaitIsNilWhenTheStepDidNotWait(t *testing.T) {
	if got := hermod.StepWaitFrom(hermod.WithStepWait(t.Context())); got != nil {
		t.Errorf("StepWaitFrom = %+v for a step that never waited, want nil", got)
	}
	// Without a slot, adding is a no-op rather than a panic: previews and
	// tests run steps with no recorder.
	hermod.AddStepWait(context.Background(), time.Second, hermod.ErrBusy)
	if got := hermod.StepWaitFrom(context.Background()); got != nil {
		t.Errorf("StepWaitFrom without a slot = %+v, want nil", got)
	}
}

// The reader gets a copy: a nested step still adding to the slot must not
// change a step that has already been recorded.
func TestStepWaitFromReturnsACopy(t *testing.T) {
	ctx := hermod.WithStepWait(t.Context())
	hermod.AddStepWait(ctx, time.Second, &hermod.Busy{Holders: []hermod.Holder{{Kind: "SQL step"}}})
	first := hermod.StepWaitFrom(ctx)
	first.Holders[0].Kind = "changed"
	if again := hermod.StepWaitFrom(ctx); again.Holders[0].Kind != "SQL step" {
		t.Errorf("a caller's change reached the slot: %+v", again.Holders)
	}
}

func TestStepWaitIsSafeForConcurrentSteps(t *testing.T) {
	ctx := hermod.WithStepWait(t.Context())
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() { hermod.AddStepWait(ctx, time.Millisecond, hermod.ErrBusy) })
	}
	wg.Wait()
	if got := hermod.StepWaitFrom(ctx); got.For != 50*time.Millisecond {
		t.Errorf("For = %s, want 50ms", got.For)
	}
}

// A step that waited behind Hermod's own long queries used to say only which
// queries they were: nothing about why they were slow or what would fix them,
// though a timed-out lookup already got index suggestions. The busy answer now
// carries a way to check the holders' plans, and the first wait that names
// holders runs it once, keeping what it finds on each holder.
func TestStepWaitKeepsWhatTheHoldersPlansSay(t *testing.T) {
	ctx := hermod.WithStepWait(t.Context())
	calls := 0
	explained := []hermod.Holder{{WorkflowID: "wf-dwh", NodeID: "n7", Kind: "SQL step", Running: 35 * time.Second,
		Verdict: "reads every row of public.sales",
		Findings: []hermod.PlanFinding{{Rule: "seq_scan", Severity: "warn", Table: "public.sales",
			Title: "Full scan", Proposal: "CREATE INDEX CONCURRENTLY ON public.sales (updated_at);"}}}}
	busy := &hermod.Busy{
		Holders: []hermod.Holder{{WorkflowID: "wf-dwh", NodeID: "n7", Kind: "SQL step", Running: 35 * time.Second}},
		Explain: func(context.Context) []hermod.Holder { calls++; return explained },
	}
	hermod.AddStepWait(ctx, time.Second, busy)
	hermod.AddStepWait(ctx, time.Second, busy)

	got := hermod.StepWaitFrom(ctx)
	if calls != 1 {
		t.Errorf("Explain ran %d times, want once per step", calls)
	}
	if len(got.Holders) != 1 || got.Holders[0].Verdict != explained[0].Verdict ||
		len(got.Holders[0].Findings) != 1 || got.Holders[0].Findings[0].Proposal == "" {
		t.Errorf("Holders = %+v, want the explained holders", got.Holders)
	}
	got.Holders[0].Findings[0].Proposal = "changed"
	if again := hermod.StepWaitFrom(ctx); again.Holders[0].Findings[0].Proposal == "changed" {
		t.Error("a caller's change to a finding reached the slot")
	}
}

// Explaining is best effort: when it finds nothing the holders the answer
// named are kept as they were.
func TestStepWaitKeepsTheNamedHoldersWhenExplainFindsNothing(t *testing.T) {
	ctx := hermod.WithStepWait(t.Context())
	hermod.AddStepWait(ctx, time.Second, &hermod.Busy{
		Holders: []hermod.Holder{{WorkflowID: "wf", Kind: "SQL step"}},
		Explain: func(context.Context) []hermod.Holder { return nil },
	})
	if got := hermod.StepWaitFrom(ctx); len(got.Holders) != 1 || got.Holders[0].WorkflowID != "wf" {
		t.Errorf("Holders = %+v, want the named holder kept", got.Holders)
	}
}

// The raw trace is served to anyone who can see the waiting workflow, not the
// holders' ones, so it drops what their plans say: findings name their tables.
func TestStepWaitWithoutPlansDropsVerdictsAndFindings(t *testing.T) {
	w := &hermod.StepWait{For: time.Second, Holders: []hermod.Holder{
		{WorkflowID: "wf", Kind: "SQL step", Verdict: "slow", Findings: []hermod.PlanFinding{{Rule: "seq_scan"}}},
	}}
	got := w.WithoutPlans()
	if got.Holders[0].Verdict != "" || got.Holders[0].Findings != nil || got.Holders[0].WorkflowID != "wf" {
		t.Errorf("WithoutPlans = %+v", got.Holders)
	}
	if w.Holders[0].Verdict != "slow" {
		t.Error("WithoutPlans changed the original")
	}
	if (*hermod.StepWait)(nil).WithoutPlans() != nil {
		t.Error("nil.WithoutPlans() is not nil")
	}
}

// A DB Lookup that waited for a connection was told about the queries ahead
// of it and nothing about its own, though its own query can be what keeps it
// slow once it gets a connection. A busy answer can carry a way to read the
// waiting step's own plan; the first answer with one runs it, once.
func TestStepWaitKeepsWhatTheStepsOwnPlanSays(t *testing.T) {
	ctx := hermod.WithStepWait(t.Context())
	calls := 0
	busy := &hermod.Busy{Self: func(context.Context) *hermod.Holder {
		calls++
		return &hermod.Holder{Kind: "lookup", Findings: []hermod.PlanFinding{{Rule: "wrapped_column", Proposal: "CREATE INDEX ..."}}}
	}}
	hermod.AddStepWait(ctx, time.Second, busy)
	hermod.AddStepWait(ctx, time.Second, busy)
	got := hermod.StepWaitFrom(ctx)
	if calls != 1 {
		t.Errorf("Self ran %d times, want once per step", calls)
	}
	if got.Self == nil || len(got.Self.Findings) != 1 {
		t.Fatalf("Self = %+v, want the step's own finding", got.Self)
	}
	got.Self.Findings[0].Proposal = "changed"
	if again := hermod.StepWaitFrom(ctx); again.Self.Findings[0].Proposal == "changed" {
		t.Error("a caller's change to the step's own finding reached the slot")
	}
}

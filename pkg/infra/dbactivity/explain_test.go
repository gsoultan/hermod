// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package dbactivity

import (
	"context"
	"database/sql"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
)

type fakePlanner struct {
	calls atomic.Int32
	plans map[string]Plan
}

func (f *fakePlanner) PlanHeld(_ context.Context, _ *sql.DB, statement string) (Plan, error) {
	f.calls.Add(1)
	if p, ok := f.plans[statement]; ok {
		return p, nil
	}
	return Plan{}, errors.New("not planned")
}

// A step that waited behind long SQL steps was told only which steps they
// were. Explain reads each holder's plan, so the wait can say what made it
// slow and what would fix it -- an index only when the plan finds one.
func TestExplainKeepsEachHoldersPlanFindings(t *testing.T) {
	now := time.Now()
	pool := &sql.DB{}
	slow := Plan{Verdict: "reads every row of public.sales", Findings: []hermod.PlanFinding{
		{Rule: "seq_scan", Severity: "warn", Table: "public.sales", Proposal: "CREATE INDEX CONCURRENTLY ON public.sales (updated_at);"}}}
	p := &fakePlanner{plans: map[string]Plan{
		"UPDATE sales SET x = $1 WHERE updated_at > $2": slow,
		"SELECT 1": {Verdict: "fine"},
	}}
	ctx := context.WithValue(t.Context(), hermod.RegistryKey, p)
	qs := []Query{
		{Kind: SQLStep, WorkflowID: "dwh", NodeID: "n1", Started: now.Add(-35 * time.Second), Pool: pool,
			Statement: "UPDATE sales SET x = $1 WHERE updated_at > $2"},
		{Kind: SQLStep, WorkflowID: "dwh", NodeID: "n2", Started: now.Add(-9 * time.Second), Pool: pool, Statement: "SELECT 1"},
		{Kind: SourcePoll, WorkflowID: "poll", Started: now.Add(-5 * time.Second)},
	}
	d := newDatabase("k")

	got := d.Explain(ctx, qs, now)
	if len(got) != 3 {
		t.Fatalf("Explain = %+v, want 3 holders", got)
	}
	if got[0].Verdict != slow.Verdict || len(got[0].Findings) != 1 || got[0].Findings[0].Proposal == "" {
		t.Errorf("holder 0 = %+v, want the slow plan's finding", got[0])
	}
	if got[1].Verdict != "fine" || len(got[1].Findings) != 0 {
		t.Errorf("holder 1 = %+v, want a verdict and no finding", got[1])
	}
	if got[2].Verdict != "" || got[2].Findings != nil {
		t.Errorf("holder 2 (no statement) = %+v, want it unexplained", got[2])
	}
	if got[0].WorkflowID != "dwh" || got[0].Running != 35*time.Second {
		t.Errorf("holder 0 lost its name or age: %+v", got[0])
	}

	// Many steps wait behind the same queries; each statement is planned once.
	d.Explain(ctx, qs, now)
	if n := p.calls.Load(); n != 2 {
		t.Errorf("planner ran %d times for two statements explained twice, want 2", n)
	}
}

// A failed plan, or no planner at all, leaves the holders as Holders names them.
func TestExplainWithoutAPlanNamesTheHoldersOnly(t *testing.T) {
	now := time.Now()
	qs := []Query{{Kind: SQLStep, WorkflowID: "dwh", Started: now.Add(-time.Minute), Pool: &sql.DB{}, Statement: "CALL refresh()"}}
	d := newDatabase("k")
	for _, ctx := range []context.Context{
		t.Context(),
		context.WithValue(t.Context(), hermod.RegistryKey, &fakePlanner{}),
	} {
		got := d.Explain(ctx, qs, now)
		if len(got) != 1 || got[0].Verdict != "" || got[0].Findings != nil || got[0].WorkflowID != "dwh" {
			t.Errorf("Explain = %+v, want the holder named and nothing more", got)
		}
	}
}

// Explainer is what a busy answer carries: it explains later, on the context
// of the step that waited.
func TestExplainerExplainsOnTheWaitingStepsContext(t *testing.T) {
	now := time.Now()
	p := &fakePlanner{plans: map[string]Plan{"SELECT 1": {Verdict: "fine"}}}
	qs := []Query{{Kind: SQLStep, Started: now, Pool: &sql.DB{}, Statement: "SELECT 1"}}
	explain := newDatabase("k").Explainer(qs, now)
	if got := explain(context.WithValue(t.Context(), hermod.RegistryKey, p)); len(got) != 1 || got[0].Verdict != "fine" {
		t.Errorf("Explainer() = %+v", got)
	}
	if newDatabase("k").Explainer(nil, now) != nil {
		t.Error("Explainer(nil) is not nil")
	}
}

// A waiting lookup's own query is read through the same cache as the holders'.
func TestExplainOneReadsASingleQuerysPlan(t *testing.T) {
	p := &fakePlanner{plans: map[string]Plan{"SELECT kind FROM t WHERE lower(code) = $1": {Findings: []hermod.PlanFinding{{Rule: "wrapped_column"}}}}}
	ctx := context.WithValue(t.Context(), hermod.RegistryKey, p)
	d := newDatabase("k")
	q := Query{Kind: Lookup, WorkflowID: "wf", NodeID: "lk", Pool: &sql.DB{}, Statement: "SELECT kind FROM t WHERE lower(code) = $1"}
	explain := d.SelfExplainer(q)
	got := explain(ctx)
	if got == nil || got.Kind != "lookup" || len(got.Findings) != 1 {
		t.Fatalf("SelfExplainer() = %+v, want the lookup's finding", got)
	}
	explain(ctx)
	if n := p.calls.Load(); n != 1 {
		t.Errorf("planned %d times, want once", n)
	}
	if d.SelfExplainer(Query{Kind: Lookup}) != nil {
		t.Error("a query without a statement has an explainer")
	}
	if got := explain(t.Context()); got != nil {
		t.Errorf("without a planner = %+v, want nil", got)
	}
}

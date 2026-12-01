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
	"time"

	"github.com/gsoultan/hermod"
)

// Plan is what a held query's plan says: why it is slow, and the findings
// worth acting on (indexes to add, conditions to rewrite). No findings means
// the plan has nothing to change.
type Plan struct {
	Verdict  string
	Findings []hermod.PlanFinding
}

// Planner reads the plan of a statement Hermod has running, without running
// it. The engine's registry is one, found on a step's context under
// hermod.RegistryKey, as DB Lookup finds its SlowLookupPlanner.
type Planner interface {
	PlanHeld(ctx context.Context, db *sql.DB, statement string) (Plan, error)
}

const (
	// explainTimeout bounds reading one holder's plan. A step waiting behind
	// long queries reads it on the same database, so it must not add much to
	// the wait, nor wait long for a connection when the pool is full.
	explainTimeout = 3 * time.Second
	// planKept is how long a plan is reused before it is read again: the
	// statement does not change, and its tables' indexes rarely do.
	planKept = 10 * time.Minute
	// failedPlanKept is how long a plan that could not be read is left alone,
	// so steps waiting behind it do not each try.
	failedPlanKept = time.Minute
	// plansKept bounds the cache: per database, a few statements at most are
	// ever long enough to be waited behind.
	plansKept = 64
)

// heldPlan is one statement's plan, being read until done is closed.
type heldPlan struct {
	done chan struct{}
	at   time.Time
	plan Plan
	ok   bool
}

// Explainer is what a busy answer carries as hermod.Busy.Explain: it explains
// qs later, on the context of the step that waited. Nil when there is nothing
// to explain.
func (d *Database) Explainer(qs []Query, now time.Time) func(context.Context) []hermod.Holder {
	if len(qs) == 0 {
		return nil
	}
	return func(ctx context.Context) []hermod.Holder { return d.Explain(ctx, qs, now) }
}

// SelfExplainer is what a busy answer carries as hermod.Busy.Self: it reads
// the plan of q, the waiting step's own query, later, on that step's context.
// It returns nil when the plan cannot be read. Nil when q has no statement.
func (d *Database) SelfExplainer(q Query) func(context.Context) *hermod.Holder {
	if d == nil || q.Statement == "" || q.Pool == nil {
		return nil
	}
	return func(ctx context.Context) *hermod.Holder {
		p, _ := ctx.Value(hermod.RegistryKey).(Planner)
		if p == nil {
			return nil
		}
		plan, ok := d.plan(ctx, p, q)
		if !ok {
			return nil
		}
		return &hermod.Holder{WorkflowID: q.WorkflowID, NodeID: q.NodeID, Kind: string(q.Kind),
			Verdict: plan.Verdict, Findings: plan.Findings}
	}
}

// Explain returns qs as holders (see Holders) with what each one's plan says.
// A holder without a statement, a plan that cannot be read, or a context with
// no Planner leaves the holder as Holders names it. Each statement is planned
// at most once per planKept on this database, however many steps wait behind it.
func (d *Database) Explain(ctx context.Context, qs []Query, now time.Time) []hermod.Holder {
	hs := Holders(qs, now)
	p, _ := ctx.Value(hermod.RegistryKey).(Planner)
	if p == nil {
		return hs
	}
	for i, q := range qs {
		if q.Statement == "" || q.Pool == nil {
			continue
		}
		if plan, ok := d.plan(ctx, p, q); ok {
			hs[i].Verdict, hs[i].Findings = plan.Verdict, plan.Findings
		}
	}
	return hs
}

// plan is q's plan from the cache, reading it when there is none or it is
// stale. A caller that finds another reading it waits for that one.
func (d *Database) plan(ctx context.Context, p Planner, q Query) (Plan, bool) {
	hp, read := d.claimPlan(q.Statement, time.Now())
	if read {
		pctx, cancel := context.WithTimeout(ctx, explainTimeout)
		plan, err := p.PlanHeld(pctx, q.Pool, q.Statement)
		cancel()
		hp.plan, hp.ok, hp.at = plan, err == nil, time.Now()
		close(hp.done)
	}
	select {
	case <-hp.done:
		return hp.plan, hp.ok
	case <-ctx.Done():
		return Plan{}, false
	}
}

// claimPlan returns the statement's entry, and whether the caller must read
// it: there was none, or it has expired.
func (d *Database) claimPlan(statement string, now time.Time) (*heldPlan, bool) {
	d.plansMu.Lock()
	defer d.plansMu.Unlock()
	if hp, ok := d.plans[statement]; ok && !hp.expired(now) {
		return hp, false
	}
	if d.plans == nil {
		d.plans = map[string]*heldPlan{}
	}
	d.dropPlansLocked(now)
	hp := &heldPlan{done: make(chan struct{})}
	d.plans[statement] = hp
	return hp, true
}

// expired reports whether a read plan is due to be read again. One still
// being read never is.
func (hp *heldPlan) expired(now time.Time) bool {
	select {
	case <-hp.done:
	default:
		return false
	}
	kept := planKept
	if !hp.ok {
		kept = failedPlanKept
	}
	return now.Sub(hp.at) >= kept
}

// dropPlansLocked forgets expired plans and, at the bound, the oldest read one.
func (d *Database) dropPlansLocked(now time.Time) {
	for s, hp := range d.plans {
		if hp.expired(now) {
			delete(d.plans, s)
		}
	}
	if len(d.plans) < plansKept {
		return
	}
	var oldest string
	var at time.Time
	for s, hp := range d.plans {
		select {
		case <-hp.done:
		default:
			continue
		}
		if oldest == "" || hp.at.Before(at) {
			oldest, at = s, hp.at
		}
	}
	delete(d.plans, oldest)
}

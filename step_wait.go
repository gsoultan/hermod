// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package hermod

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"
)

// StepWait is how long one workflow step waited for room on its database or
// API, and what held it.
//
// A step that answers busy is waited out rather than failed (see ErrBusy), so
// it succeeds, only later. Before this was recorded, that left nothing in the
// run but a longer duration: the Runs view could not say the step had waited,
// or behind whom.
type StepWait struct {
	// For is the time spent waiting, which is part of the step's duration.
	For time.Duration `json:"for"`
	// Reason is the first busy answer, which says where the wait was.
	Reason string `json:"reason,omitempty"`
	// Holders are Hermod's own long queries on the database when the step
	// was refused, longest first. Empty when the answer named none.
	Holders []Holder `json:"holders,omitempty"`
	// Self is what the plan of the waiting step's own query says, when its
	// busy answer could read it (Busy.Self); nil otherwise.
	Self *Holder `json:"self,omitempty"`
}

// Holder is a query Hermod had running on a database that another step waited
// behind. It names the query's workflow and step, never its text, which can
// hold personal data.
type Holder struct {
	WorkflowID string        `json:"workflow_id,omitempty"`
	NodeID     string        `json:"node_id,omitempty"`
	Kind       string        `json:"kind"`
	Running    time.Duration `json:"running"`
	// Verdict is what the query's plan says about why it is slow, when Hermod
	// could read the plan (Busy.Explain); empty otherwise.
	Verdict string `json:"verdict,omitempty"`
	// Findings are the plan's findings worth acting on: indexes to add and
	// conditions to rewrite. Empty when the plan finds nothing to change.
	Findings []PlanFinding `json:"findings,omitempty"`
}

// clone copies h with its own findings, so a caller cannot reach the slot.
func (h Holder) clone() Holder {
	h.Findings = slices.Clone(h.Findings)
	for i := range h.Findings {
		h.Findings[i].Defeats = slices.Clone(h.Findings[i].Defeats)
	}
	return h
}

func cloneHolders(hs []Holder) []Holder {
	if hs == nil {
		return nil
	}
	out := make([]Holder, len(hs))
	for i, h := range hs {
		out[i] = h.clone()
	}
	return out
}

// WithoutPlans is w without what the holders' plans say, for a reader that
// cannot tell whether the caller may see the holders' workflows: findings name
// their tables. Nil stays nil.
func (w *StepWait) WithoutPlans() *StepWait {
	if w == nil {
		return nil
	}
	out := *w
	out.Holders = make([]Holder, len(w.Holders))
	for i, h := range w.Holders {
		h.Verdict, h.Findings = "", nil
		out.Holders[i] = h
	}
	if w.Holders == nil {
		out.Holders = nil
	}
	return &out
}

// stepWaitSlot collects one step's waits. It is locked because a step that
// fans out (a pipeline, a subflow) can run nested steps on the same context
// at once.
type stepWaitSlot struct {
	mu     sync.Mutex
	wait   StepWait
	waited bool
	// selfRead is set once the step's own plan has been asked for.
	selfRead bool
	pictures []Picture
}

type stepWaitKey struct{}

// WithStepWait returns ctx with an empty slot for the step about to run on
// it. Whatever records the step reads it afterwards with StepWaitFrom.
func WithStepWait(ctx context.Context) context.Context {
	return context.WithValue(ctx, stepWaitKey{}, &stepWaitSlot{})
}

// AddStepWait records that the step running on ctx waited d after the busy
// answer err. Waits add up; the first answer's reason is kept, and holders
// come from the first answer that named any. That answer's Explain, when it
// has one, then reads the holders' plans, once per step, outside the slot's
// lock because it asks the database. Without a slot -- a preview, a test -- it
// does nothing.
func AddStepWait(ctx context.Context, d time.Duration, err error) {
	slot, ok := ctx.Value(stepWaitKey{}).(*stepWaitSlot)
	if !ok {
		return
	}
	b, _ := errors.AsType[*Busy](err)
	slot.mu.Lock()
	slot.waited = true
	slot.wait.For += d
	if slot.wait.Reason == "" && err != nil {
		slot.wait.Reason = err.Error()
	}
	named := len(slot.wait.Holders) == 0 && b != nil && len(b.Holders) > 0
	if named {
		slot.wait.Holders = cloneHolders(b.Holders)
	}
	readSelf := !slot.selfRead && b != nil && b.Self != nil
	if readSelf {
		slot.selfRead = true
	}
	slot.mu.Unlock()
	if named && b.Explain != nil {
		if explained := b.Explain(ctx); len(explained) > 0 {
			slot.mu.Lock()
			slot.wait.Holders = cloneHolders(explained)
			slot.mu.Unlock()
		}
	}
	if readSelf {
		if self := b.Self(ctx); self != nil {
			c := self.clone()
			slot.mu.Lock()
			slot.wait.Self = &c
			slot.mu.Unlock()
		}
	}
}

// StepWaitFrom returns a copy of what the step running on ctx waited, or nil
// when it did not wait.
func StepWaitFrom(ctx context.Context) *StepWait {
	slot, ok := ctx.Value(stepWaitKey{}).(*stepWaitSlot)
	if !ok {
		return nil
	}
	slot.mu.Lock()
	defer slot.mu.Unlock()
	if !slot.waited {
		return nil
	}
	w := slot.wait
	w.Holders = cloneHolders(w.Holders)
	if w.Self != nil {
		c := w.Self.clone()
		w.Self = &c
	}
	return &w
}

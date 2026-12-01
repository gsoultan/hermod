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

import (
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/gsoultan/hermod/internal/storage"
)

// failureBook gathers the failures the engines report between two writes to
// the workflow error store, and remembers which problems it has alerted on.
//
// A failure arrives on the processing path, so noting it is a map update
// under a lock and nothing more: no store call, no alert. Five hundred
// failures of one problem in a few seconds become one row update.
type failureBook struct {
	mu sync.Mutex
	// pending is what was counted since the last flush, by problem id.
	pending map[string]notedFailure
	// alerts is the problems alerted on and not yet recovered, by id.
	alerts map[string]*failureAlert
}

// notedFailure is a problem's failures since the last flush, with the names
// an alert needs, taken from the workflow as its engine was started.
type notedFailure struct {
	err  storage.WorkflowError
	flow string
	step string
	// bestFix is the diagnosis's first suggested step, if it has one.
	bestFix string
}

// failureAlert is a problem alerted on: when, and its latest failure since.
type failureAlert struct {
	sentAt       time.Time
	lastFailedAt time.Time
	workflowID   string
	flow         string
	step         string
}

func newFailureBook() *failureBook {
	return &failureBook{pending: map[string]notedFailure{}, alerts: map[string]*failureAlert{}}
}

// note counts one report.
func (b *failureBook) note(n notedFailure) {
	b.mu.Lock()
	defer b.mu.Unlock()
	cur, ok := b.pending[n.err.ID]
	if !ok {
		b.pending[n.err.ID] = n
		return
	}
	cur.err = storage.MergeWorkflowError(cur.err, n.err)
	if n.bestFix != "" {
		cur.bestFix = n.bestFix
	}
	b.pending[n.err.ID] = cur
}

// take empties what is pending and returns it, oldest failure first.
func (b *failureBook) take() []notedFailure {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.pending) == 0 {
		return nil
	}
	out := slices.SortedFunc(maps.Values(b.pending), func(a, c notedFailure) int {
		return a.err.FirstFailedAt.Compare(c.err.FirstFailedAt)
	})
	clear(b.pending)
	return out
}

// putBack returns failures a flush could not write, so the next flush tries
// again rather than losing the count.
func (b *failureBook) putBack(ns []notedFailure) {
	for _, n := range ns {
		b.note(n)
	}
}

// due decides the alerts for what was just written: a problem not alerted on
// within every is due a failing alert, and an alerted problem quiet for
// quietFor is due a recovery. Recovered problems are forgotten.
func (b *failureBook) due(now time.Time, written []notedFailure, every, quietFor time.Duration) (failing []notedFailure, recovered []failureAlert) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, n := range written {
		if n.err.Kind != storage.WorkflowErrorMessages {
			continue
		}
		a := b.alerts[n.err.ID]
		if a == nil || now.Sub(a.sentAt) >= every {
			failing = append(failing, n)
			b.alerts[n.err.ID] = &failureAlert{sentAt: now, lastFailedAt: n.err.LastFailedAt,
				workflowID: n.err.WorkflowID, flow: n.flow, step: n.step}
			continue
		}
		if n.err.LastFailedAt.After(a.lastFailedAt) {
			a.lastFailedAt = n.err.LastFailedAt
		}
	}
	for id, a := range b.alerts {
		if now.Sub(a.lastFailedAt) >= quietFor {
			recovered = append(recovered, *a)
			delete(b.alerts, id)
		}
	}
	return failing, recovered
}

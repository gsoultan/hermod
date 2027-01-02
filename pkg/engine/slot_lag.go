// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package engine

import (
	"sync"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/engine/telemetry"
)

// slotLagGauge keeps hermod_postgres_slot_lag_bytes to what was just
// measured. A gauge holds its last value until told otherwise, so a slot that
// can no longer be measured is taken out: no number is honest, an old one
// reads as a slot that keeps up.
//
// The health check publishes and the stop closes, and the stop does not wait
// for a check under way, so the two share a lock.
type slotLagGauge struct {
	mu        sync.Mutex
	published map[string]bool
	closed    bool
}

// publish sets the series of each slot and removes those not in lags. Slots
// of the same name, on two servers, show the one further behind.
func (g *slotLagGauge) publish(workflowID string, lags []hermod.SlotLag) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return
	}
	g.set(workflowID, lags)
}

// close removes every slot and refuses later ones, so that a health check
// that outlives the stop can neither bring a slot back nor remove one that the
// restarted workflow published.
func (g *slotLagGauge) close(workflowID string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.set(workflowID, nil)
	g.closed = true
}

func (g *slotLagGauge) set(workflowID string, lags []hermod.SlotLag) {
	worst := make(map[string]uint64, len(lags))
	for _, l := range lags {
		worst[l.Slot] = max(worst[l.Slot], l.Bytes)
	}
	for slot := range g.published {
		if _, ok := worst[slot]; !ok {
			telemetry.PostgresSlotLag.Delete(prometheus.Labels{"workflow_id": workflowID, "slot_name": slot})
			delete(g.published, slot)
		}
	}
	for slot, bytes := range worst {
		telemetry.PostgresSlotLag.WithLabelValues(workflowID, slot).Set(float64(bytes))
		if g.published == nil {
			g.published = map[string]bool{}
		}
		g.published[slot] = true
	}
}

// publishSlotLag publishes what the source's last GetLag measured.
func (r *Runner) publishSlotLag() {
	var lags []hermod.SlotLag
	if sr, ok := r.engine.currentSource().(hermod.SlotLagReporter); ok {
		lags = sr.SlotLags()
	}
	r.slotLag.publish(r.engine.workflowID, lags)
}

// forgetSlotLag takes the workflow's slots off the gauge: its source is
// unreachable, or it stopped.
func (r *Runner) forgetSlotLag() { r.slotLag.publish(r.engine.workflowID, nil) }

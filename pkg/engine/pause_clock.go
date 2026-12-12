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
	"sync/atomic"
	"time"
)

// pauseClock totals the time the engine has spent paused on a failed message,
// waiting for someone to retry or skip it. Pauses never overlap: hold takes
// the one pause slot before it begins one.
//
// It is read twice per message, so it is two atomics rather than a lock.
type pauseClock struct {
	total atomic.Int64 // nanoseconds of the pauses that have ended
	since atomic.Int64 // UnixNano the current pause began; 0 when not paused
}

// begin marks the start of a pause.
func (c *pauseClock) begin(now time.Time) {
	c.since.Store(now.UnixNano())
}

// end marks the end of the pause begin started.
func (c *pauseClock) end(now time.Time) {
	began := c.since.Load()
	if began == 0 {
		return
	}
	c.total.Add(now.UnixNano() - began)
	c.since.Store(0)
}

// paused is the time spent paused up to now, counting a pause still going on.
// A read that lands between end's two stores can count the ending pause twice
// for an instant; processingTime clamps at zero, so that can only make one
// message look quicker by the length of that pause, never negative.
func (c *pauseClock) paused(now time.Time) time.Duration {
	d := c.total.Load()
	if began := c.since.Load(); began != 0 {
		d += now.UnixNano() - began
	}
	return time.Duration(d)
}

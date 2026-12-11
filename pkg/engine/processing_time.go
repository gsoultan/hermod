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

import "time"

// messageClock times one message: when it started, and how long the engine
// had been paused by then.
type messageClock struct {
	start  time.Time
	paused time.Duration
}

// wall is the time since the message started, pauses included.
func (c messageClock) wall() time.Duration {
	return time.Since(c.start)
}

// startClock starts timing a message.
func (e *Engine) startClock() messageClock {
	now := time.Now()
	return messageClock{start: now, paused: e.pauses.paused(now)}
}

// processingTime is the time since c started, less the time the workflow
// spent paused on a failed message meanwhile. That wait is a person's, not
// the workflow's: counted, one message held for an hour made the average
// latency read minutes for a flow whose messages take milliseconds.
func (e *Engine) processingTime(c messageClock) time.Duration {
	now := time.Now()
	d := now.Sub(c.start) - (e.pauses.paused(now) - c.paused)
	return max(d, 0)
}

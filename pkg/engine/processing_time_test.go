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
	"context"
	"errors"
	"testing"
	"time"
)

// The pause clock counts a pause that is still going on, so a message that
// finishes during someone else's pause is not charged for that pause either.
func TestPauseClockCountsFinishedAndOngoingPauses(t *testing.T) {
	var c pauseClock
	t0 := time.Unix(1_000, 0)

	if got := c.paused(t0); got != 0 {
		t.Fatalf("paused before any pause = %v, want 0", got)
	}
	c.begin(t0)
	if got := c.paused(t0.Add(3 * time.Second)); got != 3*time.Second {
		t.Errorf("paused during a pause = %v, want 3s", got)
	}
	c.end(t0.Add(5 * time.Second))
	if got := c.paused(t0.Add(time.Hour)); got != 5*time.Second {
		t.Errorf("paused after the pause = %v, want 5s", got)
	}
	c.begin(t0.Add(2 * time.Hour))
	c.end(t0.Add(2*time.Hour + time.Second))
	if got := c.paused(t0.Add(3 * time.Hour)); got != 6*time.Second {
		t.Errorf("paused after two pauses = %v, want 6s", got)
	}
}

// The workflow's average latency counted the time a message sat paused on a
// failure waiting for someone to retry or skip it. One message held for 47
// minutes moved the average (a moving average weighted 1/10) to about 4.7
// minutes, and it stayed there: Home showed "Average latency 282,188 ms" for
// a webhook flow whose messages take milliseconds. The time the workflow is
// paused waiting for a person is not time spent processing, so it is left out.
func TestProcessingTimeLeavesOutTimeSpentPausedOnAFailure(t *testing.T) {
	sink := &healingSink{err: errors.New("bad value")}
	eng, halts := pausingEngine(t, &parkingSink{})
	msg := failingMessage(t, `{"id":1}`)

	clock := eng.startClock()
	done := make(chan error, 1)
	go func() { done <- eng.writeToSink(context.Background(), sink, msg, "sink-a", -1) }()
	h := waitHalt(t, halts)

	const held = 400 * time.Millisecond
	time.Sleep(held)
	sink.heal()
	if err := eng.Resolve(h.ID, Resolution{Action: HaltRetry}); err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("writeToSink = %v after a retry that went through", err)
	}

	wall := clock.wall()
	got := eng.processingTime(clock)
	if wall < held {
		t.Fatalf("wall time %v is shorter than the %v the message was held; the test did not pause", wall, held)
	}
	if got >= held/2 {
		t.Errorf("processing time = %v of %v wall; want the %v spent paused left out", got, wall, held)
	}
	if got < 0 {
		t.Errorf("processing time = %v; it must never be negative", got)
	}
}

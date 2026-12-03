// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package txgroup

import (
	"strings"
	"sync"
	"testing"
	"time"
)

type panicLines struct {
	mu    sync.Mutex
	lines []string
}

func (l *panicLines) Debug(string, ...any) {}
func (l *panicLines) Info(string, ...any)  {}
func (l *panicLines) Warn(string, ...any)  {}
func (l *panicLines) Error(msg string, _ ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, msg)
}

func (l *panicLines) count() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for _, line := range l.lines {
		if strings.Contains(line, "panicked") {
			n++
		}
	}
	return n
}

// The reaper sweeps on a goroutine of its own. A panic in a sweep — here, a
// sink with no coordinator — ended the process and every workflow on it. It
// must be logged, and the reaper must keep sweeping.
func TestAPanicInAReapSweepIsLoggedAndTheReaperGoesOn(t *testing.T) {
	logs := &panicLines{}
	s := &Sink{logger: logs}
	stop := s.StartReaper(t.Context(), 5*time.Millisecond)
	defer stop()

	deadline := time.Now().Add(5 * time.Second)
	for logs.count() < 2 {
		if time.Now().After(deadline) {
			t.Fatalf("logged %d panicked sweep(s), want the reaper to log and go on sweeping", logs.count())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package mongodb

import (
	"strings"
	"sync"
	"testing"
	"time"
)

type errorLines struct {
	mu    sync.Mutex
	lines []string
}

func (l *errorLines) Debug(string, ...any) {}
func (l *errorLines) Info(msg string, _ ...any) {
	// The test's stand-in for a bug on the load's path.
	if strings.HasPrefix(msg, "Initial load starting") {
		panic("a bug in the initial load")
	}
}
func (l *errorLines) Warn(string, ...any) {}
func (l *errorLines) Error(msg string, _ ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, msg)
}

// The initial load runs on a goroutine of its own. A panic there — ended the process and every workflow on it. It must
// be logged on the workflow and end only the load, as a failed load does.
// The logger stands in for the bug, panicking on the load's first step.
func TestAPanicInTheInitialLoadIsLoggedNotFatal(t *testing.T) {
	logs := &errorLines{}
	m := &MongoDBSource{collection: "orders", logger: logs}
	done := make(chan struct{})
	go m.runInitialLoad(t.Context(), done)

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the initial load never finished")
	}
	logs.mu.Lock()
	defer logs.mu.Unlock()
	if len(logs.lines) == 0 || !strings.Contains(strings.Join(logs.lines, "\n"), "panicked") {
		t.Errorf("logged %q, want an ERROR saying the load panicked", logs.lines)
	}
}

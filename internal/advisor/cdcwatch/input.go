// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package cdcwatch

import (
	"context"
	"time"
)

// Thresholds decide when a holder becomes a problem.
type Thresholds struct {
	// StaleAfter is how long a holder may go unread before it counts as
	// one nobody reads. Shorter than that is a restart, not a problem.
	StaleAfter time.Duration `json:"stale_after"`
	// WarnBytes is how much log one holder may keep before it is a warning.
	WarnBytes int64 `json:"warn_bytes"`
}

// DefaultThresholds: unread for an hour, or holding 10 GiB.
func DefaultThresholds() Thresholds {
	return Thresholds{StaleAfter: time.Hour, WarnBytes: 10 << 30}
}

func (t Thresholds) withDefaults() Thresholds {
	d := DefaultThresholds()
	if t.StaleAfter <= 0 {
		t.StaleAfter = d.StaleAfter
	}
	if t.WarnBytes <= 0 {
		t.WarnBytes = d.WarnBytes
	}
	return t
}

// Owners are the Hermod sources (and their flows) that use this database,
// by what they hold on it.
type Owners struct {
	// Slots maps a PostgreSQL slot name to the sources that stream from it.
	Slots map[string][]Owner
	// Tables maps a lowercased "schema.table" (or bare "table") to the SQL
	// Server sources that capture it.
	Tables map[string][]Owner
	// Users maps a lowercased MySQL user to the Hermod sources that read
	// the binlog as that user.
	Users map[string][]Owner
	// LogMiner are the Oracle sources that read the redo logs.
	LogMiner []Owner
	// Places are where the flows that read this MySQL, MongoDB or Oracle
	// server go on reading.
	Places []SourcePlace
}

// Input is what an assessment needs besides the database's own answers.
type Input struct {
	Owners     Owners
	Thresholds Thresholds
	// InactiveSince is when the watcher first saw a slot unread, by name.
	// PostgreSQL before 17 does not record it.
	InactiveSince map[string]time.Time
	Now           time.Time

	// binlogCreated is when a MySQL server started a binlog file; nil leaves
	// that unread. It takes a connection of its own kind, not a statement.
	binlogCreated func(ctx context.Context, file string) (time.Time, error)
}

func (in Input) normalized() Input {
	in.Thresholds = in.Thresholds.withDefaults()
	if in.Now.IsZero() {
		in.Now = time.Now()
	}
	return in
}

// flows names the flows among owners; running reports whether any is on.
func flows(owners []Owner) (names []string, running bool) {
	seen := map[string]bool{}
	for _, o := range owners {
		if o.WorkflowID == "" || seen[o.WorkflowID] {
			continue
		}
		seen[o.WorkflowID] = true
		names = append(names, o.WorkflowName)
		running = running || o.Active
	}
	return names, running
}

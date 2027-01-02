// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

// Package cdcwatch finds what makes a source database keep its change log for
// a reader -- PostgreSQL replication slots, SQL Server's CDC capture job and
// capture instances, MySQL binlog readers and binlog retention -- or stops
// the database when it fills up, as Oracle's archived redo does. It looks at
// what Hermod made and what other programs did, and says what nobody reads.
// A change log that nobody consumes grows until the database's disk is full.
//
// MySQL, MongoDB and Oracle have the opposite problem: they delete the log
// whether or not it was read. There it compares where each Hermod flow goes on
// reading with what the log still holds, and warns before a stopped flow loses
// its place.
//
// It only reads. Nothing is dropped, disabled or started: each problem
// carries the command that would fix it, for a person to run.
package cdcwatch

import (
	"slices"
	"strings"
	"time"
)

// Engine names the kind of database a report is about.
type Engine string

const (
	EnginePostgres  Engine = "postgres"
	EngineSQLServer Engine = "sqlserver"
	EngineMySQL     Engine = "mysql"
	EngineMongoDB   Engine = "mongodb"
	EngineOracle    Engine = "oracle"
)

// Status is how a holder came out.
type Status string

const (
	StatusOK   Status = "ok"
	StatusWarn Status = "warn"
	StatusErr  Status = "err"
)

func (s Status) rank() int {
	switch s {
	case StatusErr:
		return 2
	case StatusWarn:
		return 1
	default:
		return 0
	}
}

// Kind is what holds the log.
type Kind string

const (
	KindLogicalSlot     Kind = "logical_slot"
	KindPhysicalSlot    Kind = "physical_slot"
	KindCaptureJob      Kind = "capture_job"
	KindCaptureInstance Kind = "capture_instance"
	KindBinlogReader    Kind = "binlog_reader"
	KindBinlogRetention Kind = "binlog_retention"
	KindArchiveArea     Kind = "archive_area"
	KindOplog           Kind = "oplog"
	KindRedoLogs        Kind = "redo_logs"
	// KindFlowPlace is where a Hermod flow goes on reading, in a log that is
	// not kept for it.
	KindFlowPlace Kind = "flow_place"
)

// State says, in one word, what is going on with a holder.
type State string

const (
	// StateReading: something reads it and keeps up.
	StateReading State = "reading"
	// StateIdle: nothing reads it, but not for long enough to matter.
	StateIdle State = "idle"
	// StateUnread: nothing has read it for longer than Thresholds.StaleAfter.
	StateUnread State = "unread"
	// StateBehind: it is read, but the reader falls behind.
	StateBehind State = "behind"
	// StateAtRisk: the server will soon delete changes a flow has not read.
	StateAtRisk State = "at_risk"
	// StateLost: the server removed log the holder needed; it can never be
	// read again.
	StateLost State = "lost"
	// StateStopped: the SQL Server capture job is not running.
	StateStopped State = "stopped"
	// StateOther: read by a program that is not Hermod. Reported, not judged.
	StateOther State = "other"
	// StateFilling: the place Oracle archives redo to is running out of room.
	StateFilling State = "filling"
	// StateFull: Oracle cannot write archived redo there.
	StateFull State = "full"
	// StateOff: Oracle does not archive redo at all.
	StateOff State = "off"
)

// Owner is a Hermod source that uses a holder, and a flow that reads that
// source. WorkflowID is empty for a source no flow uses.
type Owner struct {
	SourceID     string `json:"source_id"`
	SourceName   string `json:"source_name"`
	WorkflowID   string `json:"workflow_id,omitempty"`
	WorkflowName string `json:"workflow_name,omitempty"`
	// Active is whether that flow is switched on.
	Active bool `json:"active"`
}

// Fact is one labelled value shown with a holder.
type Fact struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// Holder is one thing on the database that keeps change log for a reader.
type Holder struct {
	Kind   Kind   `json:"kind"`
	Name   string `json:"name"`
	State  State  `json:"state"`
	Status Status `json:"status"`
	// Alert is whether this is worth interrupting someone for: a row on
	// Home and a notification. Holders that only inform stay on the
	// Diagnosis tab.
	Alert bool `json:"alert"`
	// Hermod is whether Hermod made it or reads it.
	Hermod bool `json:"hermod"`
	// Orphan marks a holder Hermod made that no Hermod source uses any more.
	Orphan bool    `json:"orphan"`
	Owners []Owner `json:"owners,omitempty"`
	// Client is the program on the other end, when the server says.
	Client   string `json:"client,omitempty"`
	Database string `json:"database,omitempty"`
	// HeldBytes is how much log the holder keeps; -1 when unknown.
	HeldBytes int64 `json:"held_bytes"`
	// LimitBytes is the server's cap on that, 0 for none.
	LimitBytes int64 `json:"limit_bytes"`
	// UnreadSeconds is how long nothing has read it; -1 when unknown or read.
	UnreadSeconds float64 `json:"unread_seconds"`
	// LeftSeconds is how long until the server starts deleting changes a flow
	// has not read; -1 when it cannot be told, 0 when it can be any moment.
	LeftSeconds float64 `json:"left_seconds"`
	// Reason says, in plain words, what is happening and why it matters.
	Reason string `json:"reason"`
	// Fix is a command for a person to run on the database; Hermod never
	// runs it.
	Fix string `json:"fix,omitempty"`
	// Caution is what to know before running Fix.
	Caution string `json:"caution,omitempty"`
	Facts   []Fact `json:"facts,omitempty"`
	// BlockedBy is the transaction that keeps a slot from moving on, when
	// that, and not its reader, is why it holds log.
	BlockedBy *Blocker `json:"blocked_by,omitempty"`
}

// Report is what one check of a database found.
type Report struct {
	Engine  Engine   `json:"engine"`
	Holders []Holder `json:"holders"`
	// Unread and Behind count holders in those states; HeldBytes adds up
	// the log every holder keeps.
	Unread    int   `json:"unread"`
	Behind    int   `json:"behind"`
	HeldBytes int64 `json:"held_bytes"`
	// Notes are the settings looked at along the way, in plain words.
	Notes []string `json:"notes,omitempty"`
	// Limited says what the role could not see, and the grant that would
	// show it. Empty when it saw everything.
	Limited   string    `json:"limited,omitempty"`
	CheckedAt time.Time `json:"checked_at"`
	// Unseen lists the holders this check could not judge, by how their
	// name begins; "" is all of them. They are not taken for cleared.
	Unseen []string `json:"-"`
}

// judged is whether the check could tell how the named holder is doing.
func (r Report) judged(name string) bool {
	return !slices.ContainsFunc(r.Unseen, func(p string) bool { return strings.HasPrefix(name, p) })
}

// Worst is the most serious status among the holders.
func (r Report) Worst() Status {
	worst := StatusOK
	for _, h := range r.Holders {
		if h.Status.rank() > worst.rank() {
			worst = h.Status
		}
	}
	return worst
}

// Alerts are the holders worth interrupting someone for.
func (r Report) Alerts() []Holder {
	var out []Holder
	for _, h := range r.Holders {
		if h.Alert {
			out = append(out, h)
		}
	}
	return out
}

// finish orders the holders worst first, biggest first, and counts them.
func (r *Report) finish() {
	slices.SortStableFunc(r.Holders, func(a, b Holder) int {
		if d := b.Status.rank() - a.Status.rank(); d != 0 {
			return d
		}
		switch {
		case a.HeldBytes > b.HeldBytes:
			return -1
		case a.HeldBytes < b.HeldBytes:
			return 1
		}
		return 0
	})
	r.Unread, r.Behind, r.HeldBytes = 0, 0, 0
	for _, h := range r.Holders {
		switch {
		case h.State == StateBehind, h.State == StateAtRisk, h.Kind == KindFlowPlace && h.State == StateLost:
			r.Behind++
		case h.State == StateUnread, h.State == StateLost, h.State == StateStopped:
			r.Unread++
		}
		r.HeldBytes = r.addHeld(h.HeldBytes)
	}
	if r.Holders == nil {
		r.Holders = []Holder{}
	}
}

// addHeld adds one holder's bytes to the total. PostgreSQL slots share
// WAL: each keeps everything from its restart point on, so the server
// holds what the oldest slot needs, not the sum of them.
func (r *Report) addHeld(n int64) int64 {
	if n <= 0 {
		return r.HeldBytes
	}
	if r.Engine == EnginePostgres {
		return max(r.HeldBytes, n)
	}
	return r.HeldBytes + n
}

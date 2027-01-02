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
	"errors"
	"fmt"
	"time"
)

// ErrChangesMissing is what a ChangesMissing error matches with errors.Is.
var ErrChangesMissing = errors.New("changes are missing from the source's change log")

// ChangesMissing says a CDC source's log moved on past the last change
// Hermod read, so the changes in between can no longer be read: SQL
// Server's cleanup job deleted them, a PostgreSQL slot was invalidated, a
// MySQL binlog was purged, MongoDB's oplog rolled over, Oracle's archived redo
// was deleted.
//
// A source returns it instead of skipping ahead. SQL Server's source used
// to move its start up to the oldest change still kept without a word, so
// a flow stopped longer than the retention period resumed with a hole in
// its data that nobody was told about. A source keeps returning it until a
// person chooses: re-read the tables, or accept the gap (see the source's
// gap_accepted setting).
type ChangesMissing struct {
	// SourceID is the Hermod source that reported it; set by the registry.
	SourceID string `json:"source_id,omitempty"`
	// Engine is the source engine: "sqlserver", "postgres", "mysql",
	// "mongodb", "oracle".
	Engine string `json:"engine"`
	// Table is the table whose changes are missing; empty for all of them.
	Table string `json:"table,omitempty"`
	// LastRead is the position of the last change Hermod read.
	LastRead string `json:"last_read"`
	// OldestKept is the oldest position the source still has. Accepting
	// the gap means continuing from here.
	OldestKept string `json:"oldest_kept"`
	// LastReadAt and OldestKeptAt are when those changes were made, when
	// the source can say.
	LastReadAt   time.Time `json:"last_read_at,omitzero"`
	OldestKeptAt time.Time `json:"oldest_kept_at,omitzero"`
	// Cause says what removed them.
	Cause string `json:"cause"`
	// Accept is what the source's gap_accepted_lsn setting must hold to
	// continue past this gap, when that is not OldestKept: a lost
	// PostgreSQL slot is accepted by its last confirmed position, since the
	// WAL head it reports as OldestKept moves on, and so do MongoDB's oldest
	// oplog entry and Oracle's oldest redo log.
	Accept string `json:"accept,omitempty"`
	// Fix says what keeps it from happening again, when the source knows
	// better than the engine's general advice to keep the log longer: a
	// failover is not a retention problem.
	Fix string `json:"fix,omitempty"`
}

// Key identifies this gap: the same gap reported again has the same key, and
// it is what accepting the gap records.
func (e *ChangesMissing) Key() string {
	if e.Accept != "" {
		return e.Accept
	}
	return e.OldestKept
}

func (e *ChangesMissing) Error() string {
	table := e.Table
	if table == "" {
		table = "the source"
	}
	return fmt.Sprintf("changes to %s after %s are missing: %s; the oldest still kept is %s",
		table, e.LastRead, e.Cause, e.OldestKept)
}

// Is makes errors.Is(err, ErrChangesMissing) true.
func (e *ChangesMissing) Is(target error) bool { return target == ErrChangesMissing }

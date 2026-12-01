// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package mssql

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/hex"
	"strings"
	"time"

	"github.com/gsoultan/hermod"
)

// resumePoint is where a table's next read starts.
type resumePoint int

const (
	// resumeAtOldest: from the oldest change SQL Server still keeps.
	resumeAtOldest resumePoint = iota
	// resumeAfterLast: from just after the last change read.
	resumeAfterLast
	// resumeMissing: changes after the last read were deleted; stop.
	resumeMissing
)

func (r resumePoint) String() string {
	return [...]string{"at oldest", "after last", "missing"}[r]
}

// resume decides where to read from. last is the last change read (nil if
// none), oldest the capture instance's minimum LSN, accepted the oldest
// LSN a person has agreed to continue from after a gap (nil if none).
func resume(last, oldest, accepted []byte) resumePoint {
	switch {
	case last == nil:
		return resumeAtOldest
	case bytes.Compare(last, oldest) >= 0:
		return resumeAfterLast
	case accepted != nil && bytes.Compare(accepted, oldest) >= 0:
		return resumeAtOldest
	default:
		return resumeMissing
	}
}

// SetAcceptedGap records that a person accepted the changes missing before
// the LSN gap_accepted_lsn names (hex, as the gap reported it). A later gap,
// past a newer oldest LSN, is reported again. An unreadable value accepts
// nothing.
func (m *MSSQLSource) SetAcceptedGap(hexLSN string) {
	b, err := hex.DecodeString(strings.TrimPrefix(strings.TrimSpace(hexLSN), "0x"))
	if err != nil || len(b) == 0 {
		b = nil
	}
	m.mu.Lock()
	m.acceptedGap = b
	m.mu.Unlock()
}

// changesMissing describes the gap, with the times SQL Server gives the two
// LSNs when it can.
func changesMissing(ctx context.Context, db *sql.DB, table string, last, oldest []byte) *hermod.ChangesMissing {
	return &hermod.ChangesMissing{
		Engine:       "sqlserver",
		Table:        table,
		LastRead:     strings.ToUpper(hex.EncodeToString(last)),
		OldestKept:   strings.ToUpper(hex.EncodeToString(oldest)),
		LastReadAt:   lsnTime(ctx, db, last),
		OldestKeptAt: lsnTime(ctx, db, oldest),
		Cause:        "SQL Server's CDC cleanup job deleted them before Hermod read them",
	}
}

// lsnTime is when the change at lsn was committed; zero when unknown.
func lsnTime(ctx context.Context, db *sql.DB, lsn []byte) time.Time {
	var t sql.NullTime
	if err := db.QueryRowContext(ctx, queryMapLSNToTime, lsn).Scan(&t); err != nil || !t.Valid {
		return time.Time{}
	}
	return t.Time.UTC()
}

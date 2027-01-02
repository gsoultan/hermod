// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package oracle

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// RedoReach is how far back the redo logs LogMiner can still read go.
type RedoReach struct {
	OldestSCN, CurrentSCN uint64
	// OldestAt and CurrentAt are when those changes were made; zero when
	// Oracle no longer knows.
	OldestAt, CurrentAt time.Time
}

// ErrRedoHidden is returned when the login may not see the redo logs.
var ErrRedoHidden = errors.New("the redo logs cannot be listed")

// hidden reports an error Oracle gives for a view the login has no grant on:
// it says the view does not exist, or that privileges are insufficient.
func hidden(err error) bool {
	s := err.Error()
	return strings.Contains(s, "ORA-00942") || strings.Contains(s, "ORA-01031") || strings.Contains(s, "ORA-41900")
}

// ReadRedoReach reads it from the database db is connected to. It needs the
// grants LogMiner itself needs.
func ReadRedoReach(ctx context.Context, db *sql.DB) (RedoReach, error) {
	conn, err := db.Conn(ctx)
	if err != nil {
		return RedoReach{}, fmt.Errorf("connect: %w", err)
	}
	defer func() { _ = conn.Close() }()
	logs, err := readableLogs(ctx, conn)
	if err != nil && hidden(err) {
		return RedoReach{}, fmt.Errorf("%w: %w", ErrRedoHidden, err)
	}
	if err != nil {
		return RedoReach{}, err
	}
	var r RedoReach
	r.OldestSCN, _ = oldestMinable(logs)
	var current string
	if err := conn.QueryRowContext(ctx, "SELECT TO_CHAR(CURRENT_SCN) FROM V$DATABASE").Scan(&current); err != nil {
		return RedoReach{}, fmt.Errorf("read the current SCN (grant SELECT ON V_$DATABASE): %w", err)
	}
	if r.CurrentSCN, err = strconv.ParseUint(current, 10, 64); err != nil {
		return RedoReach{}, fmt.Errorf("read the current SCN: %w", err)
	}
	r.OldestAt, r.CurrentAt = scnTime(ctx, conn, r.OldestSCN), scnTime(ctx, conn, r.CurrentSCN)
	return r, nil
}

// SCNTime is when the change at scn was made; zero when Oracle no longer
// knows, as it keeps that for a few days only.
func SCNTime(ctx context.Context, db *sql.DB, scn uint64) time.Time { return scnTime(ctx, db, scn) }

// SavedPlace is the SCN a LogMiner source's saved state resumes from; false
// when the state holds none.
func SavedPlace(state map[string]string) (uint64, bool) {
	pos, ok := lmPositionFromState(state)
	return pos.Low, ok
}

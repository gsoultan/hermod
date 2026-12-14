// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package sqlutil

import (
	"context"
	"database/sql"
)

type writeResultKey struct{}

// WriteResult collects what a database reported about the writes made on a
// context from WithWriteResult: the rows they changed and, where the driver
// reports one, the id the last insert generated.
type WriteResult struct {
	rowsAffected int64
	lastInsertID int64
	hasID        bool
	recorded     bool
}

// WithWriteResult asks the writes made on ctx to report their result. A sink
// whose step continues after its write uses it to answer; a write on any
// other context reports nothing and costs one context lookup.
func WithWriteResult(ctx context.Context) (context.Context, *WriteResult) {
	w := &WriteResult{}
	return context.WithValue(ctx, writeResultKey{}, w), w
}

// RecordResult adds res to the WriteResult on ctx, if there is one. Drivers
// that cannot report a count or an id (SQL Server and Oracle have no
// LastInsertId) leave that part out.
func RecordResult(ctx context.Context, res sql.Result) {
	w, _ := ctx.Value(writeResultKey{}).(*WriteResult)
	if w == nil || res == nil {
		return
	}
	w.recorded = true
	if n, err := res.RowsAffected(); err == nil {
		w.rowsAffected += n
	}
	if id, err := res.LastInsertId(); err == nil && id > 0 {
		w.lastInsertID, w.hasID = id, true
	}
}

// Answer is the result as a sink's answer: rows_affected, and last_insert_id
// when the database generated one. Nil when nothing was recorded.
func (w *WriteResult) Answer() map[string]any {
	if w == nil || !w.recorded {
		return nil
	}
	answer := map[string]any{"rows_affected": w.rowsAffected}
	if w.hasID {
		answer["last_insert_id"] = w.lastInsertID
	}
	return answer
}

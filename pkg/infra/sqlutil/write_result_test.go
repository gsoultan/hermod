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
	"database/sql"
	"errors"
	"testing"
)

type fakeResult struct {
	rows, id      int64
	rowErr, idErr error
}

func (f fakeResult) RowsAffected() (int64, error) { return f.rows, f.rowErr }
func (f fakeResult) LastInsertId() (int64, error) { return f.id, f.idErr }

func TestWriteResultSumsRowsAndKeepsTheLastID(t *testing.T) {
	ctx, w := WithWriteResult(t.Context())
	RecordResult(ctx, fakeResult{rows: 1, id: 7})
	RecordResult(ctx, fakeResult{rows: 2, id: 9})
	got := w.Answer()
	if got["rows_affected"] != int64(3) || got["last_insert_id"] != int64(9) {
		t.Errorf("answer = %v", got)
	}
}

// SQL Server and Oracle report no LastInsertId; the answer leaves it out
// rather than claiming id 0.
func TestWriteResultLeavesOutAnIDTheDriverCannotReport(t *testing.T) {
	ctx, w := WithWriteResult(t.Context())
	RecordResult(ctx, fakeResult{rows: 1, idErr: errors.New("not supported")})
	if _, ok := w.Answer()["last_insert_id"]; ok {
		t.Errorf("answer = %v", w.Answer())
	}
}

func TestWriteResultWithoutTheSlotRecordsNothing(t *testing.T) {
	RecordResult(t.Context(), fakeResult{rows: 1})
	var w *WriteResult
	if w.Answer() != nil {
		t.Error("a nil result answered")
	}
	_, w = WithWriteResult(t.Context())
	if w.Answer() != nil {
		t.Error("a write that recorded nothing answered")
	}
}

func BenchmarkRecordResultWithoutSlot(b *testing.B) {
	ctx := b.Context()
	var res sql.Result = fakeResult{rows: 1}
	b.ReportAllocs()
	for b.Loop() {
		RecordResult(ctx, res)
	}
}

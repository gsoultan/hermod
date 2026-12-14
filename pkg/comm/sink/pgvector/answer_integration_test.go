// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

//go:build integration

package pgvector

import (
	"testing"

	"github.com/gsoultan/hermod"
)

// TestPgvectorWriteAnswerReportsRowsAffected: the answer counts what the
// server says the upsert and the delete touched.
func TestPgvectorWriteAnswerReportsRowsAffected(t *testing.T) {
	dsn, _, table := requirePgvector(t)
	sink := NewSink(dsn, table, "embedding", "id", "", nil, false, "", "", "")
	t.Cleanup(func() { _ = sink.Close() })

	got, err := sink.WriteAnswer(t.Context(), newVecMsg(t, "a", hermod.OpCreate, []float64{1, 2, 3}))
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	if got["rows_affected"] != int64(1) {
		t.Fatalf("upsert answer = %v, want rows_affected 1", got)
	}
	got, err = sink.WriteAnswer(t.Context(), newVecMsg(t, "missing", hermod.OpDelete, nil))
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if got["rows_affected"] != int64(0) {
		t.Fatalf("delete of a missing row answered %v, want rows_affected 0", got)
	}
}

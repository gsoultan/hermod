// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package postgres

import (
	"testing"

	"github.com/gsoultan/hermod/pkg/comm/message"
	"github.com/gsoultan/hermod/pkg/infra/sqlutil"
)

// A continuing PostgreSQL sink passes on the row as the database stored it,
// so the steps after it can read an id or a default the database made.
func TestWriteAnswerReturnsTheStoredRow(t *testing.T) {
	dsn := bulkITDSN(t)
	setup := NewPostgresSink(dsn, "", nil, true, "", "", "", "", false, false)
	t.Cleanup(func() { _ = setup.Close() })
	if err := setup.init(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := setup.pool.Exec(t.Context(), `DROP TABLE IF EXISTS answer_it;
		CREATE TABLE answer_it (id bigserial PRIMARY KEY, order_id text UNIQUE, status text,
		created_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		t.Fatal(err)
	}

	mappings := []sqlutil.ColumnMapping{
		{SourceField: "order_id", TargetColumn: "order_id"},
		{SourceField: "status", TargetColumn: "status"},
	}
	sink := NewPostgresSink(dsn, "answer_it", mappings, true, "", "", "", "insert", false, false)
	t.Cleanup(func() { _ = sink.Close() })

	msg := message.AcquireMessage()
	defer msg.Release()
	msg.SetData("order_id", "ORD-10482")
	msg.SetData("status", "paid")

	row, err := sink.WriteAnswer(t.Context(), msg)
	if err != nil {
		t.Fatalf("WriteAnswer: %v", err)
	}
	if row["order_id"] != "ORD-10482" || row["status"] != "paid" || row["id"] == nil || row["created_at"] == nil {
		t.Fatalf("row = %#v; want the stored row with its generated id and default", row)
	}

	// Write is unchanged: same table, no row asked for.
	msg2 := message.AcquireMessage()
	defer msg2.Release()
	msg2.SetData("order_id", "ORD-10483")
	msg2.SetData("status", "paid")
	if err := sink.Write(t.Context(), msg2); err != nil {
		t.Fatalf("Write: %v", err)
	}
	var n int
	if err := setup.pool.QueryRow(t.Context(), `SELECT count(*) FROM answer_it`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("rows %d, err %v; want both writes stored once", n, err)
	}
}

// The editor's preview shows the row a write would store, then undoes it.
func TestPreviewAnswerLeavesNothingBehind(t *testing.T) {
	dsn := bulkITDSN(t)
	setup := NewPostgresSink(dsn, "", nil, true, "", "", "", "", false, false)
	t.Cleanup(func() { _ = setup.Close() })
	if err := setup.init(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := setup.pool.Exec(t.Context(), `DROP TABLE IF EXISTS answer_preview_it;
		CREATE TABLE answer_preview_it (id bigserial PRIMARY KEY, order_id text, status text DEFAULT 'new')`); err != nil {
		t.Fatal(err)
	}
	sink := NewPostgresSink(dsn, "answer_preview_it",
		[]sqlutil.ColumnMapping{{SourceField: "order_id", TargetColumn: "order_id"}}, true, "", "", "", "insert", false, false)
	t.Cleanup(func() { _ = sink.Close() })

	msg := message.AcquireMessage()
	defer msg.Release()
	msg.SetData("order_id", "ORD-1")
	row, err := sink.PreviewAnswer(t.Context(), msg)
	if err != nil || row["status"] != "new" || row["id"] == nil {
		t.Fatalf("row %#v, err %v; want the row with its default", row, err)
	}
	var n int
	if err := setup.pool.QueryRow(t.Context(), `SELECT count(*) FROM answer_preview_it`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("rows %d, err %v; a preview must leave nothing", n, err)
	}
	// And the sink still writes for real afterwards.
	if err := sink.Write(t.Context(), msg); err != nil {
		t.Fatal(err)
	}
	if err := setup.pool.QueryRow(t.Context(), `SELECT count(*) FROM answer_preview_it`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("rows %d, err %v after a real write", n, err)
	}
}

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

package mssql

import (
	"fmt"
	"testing"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/infra/sqlutil"
)

// A SQL Server sink that continues after its write answers with the rows it
// changed. SQL Server's driver reports no LastInsertId, so the answer leaves
// it out rather than claiming 0.
func TestMSSQLWriteAnswerReportsRowsAffected(t *testing.T) {
	dsn, db, table := requireMSSQL(t)
	if _, err := db.ExecContext(t.Context(), fmt.Sprintf(
		"CREATE TABLE %s (id NVARCHAR(64) PRIMARY KEY, name NVARCHAR(64))", table)); err != nil {
		t.Fatalf("create: %v", err)
	}
	mappings := []sqlutil.ColumnMapping{
		{SourceField: "$.id", TargetColumn: "id", DataType: "NVARCHAR(64)", IsPrimaryKey: true},
		{SourceField: "$.name", TargetColumn: "name", DataType: "NVARCHAR(64)"},
	}
	sink := NewMSSQLSink(dsn, table, mappings, true, "", "", "", "", false, false)
	t.Cleanup(func() { _ = sink.Close() })

	got, err := sink.WriteAnswer(t.Context(), msg(t, "a", "ada", hermod.OpCreate))
	if err != nil {
		t.Fatal(err)
	}
	if got["rows_affected"] != int64(1) {
		t.Errorf("answer = %v, want rows_affected 1", got)
	}
	if _, ok := got["last_insert_id"]; ok {
		t.Errorf("answer = %v, SQL Server reports no insert id", got)
	}
}

// A preview runs the real write in a transaction it rolls back.
func TestMSSQLPreviewAnswerRollsBack(t *testing.T) {
	dsn, db, table := requireMSSQL(t)
	if _, err := db.ExecContext(t.Context(), fmt.Sprintf(
		"CREATE TABLE %s (id NVARCHAR(64) PRIMARY KEY, name NVARCHAR(64))", table)); err != nil {
		t.Fatalf("create: %v", err)
	}
	mappings := []sqlutil.ColumnMapping{
		{SourceField: "$.id", TargetColumn: "id", DataType: "NVARCHAR(64)", IsPrimaryKey: true},
		{SourceField: "$.name", TargetColumn: "name", DataType: "NVARCHAR(64)"},
	}
	sink := NewMSSQLSink(dsn, table, mappings, true, "", "", "", "", false, false)
	t.Cleanup(func() { _ = sink.Close() })

	got, err := sink.PreviewAnswer(t.Context(), msg(t, "a", "ada", hermod.OpCreate))
	if err != nil {
		t.Fatal(err)
	}
	if got["rows_affected"] != int64(1) {
		t.Errorf("answer = %v, want rows_affected 1", got)
	}
	var n int
	if err := db.QueryRowContext(t.Context(), fmt.Sprintf("SELECT count(*) FROM %s", table)).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("%d rows after a preview, want 0", n)
	}
}

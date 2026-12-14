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

package mysql

import (
	"fmt"
	"testing"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/message"
	"github.com/gsoultan/hermod/pkg/infra/sqlutil"
)

// A MySQL sink that continues after its write answers with the id the
// insert generated, so a later step can use the new row's key.
func TestMySQLWriteAnswerReportsTheGeneratedID(t *testing.T) {
	dsn, db, table := requireMappedMySQL(t)
	if _, err := db.ExecContext(t.Context(), fmt.Sprintf(
		"CREATE TABLE %s (id BIGINT AUTO_INCREMENT PRIMARY KEY, name VARCHAR(64))", table)); err != nil {
		t.Fatalf("create: %v", err)
	}
	mappings := []sqlutil.ColumnMapping{{SourceField: "$.name", TargetColumn: "name", DataType: "VARCHAR(64)"}}
	sink := NewMySQLSink(dsn, table, mappings, true, "", "", "", "", false, false)
	t.Cleanup(func() { _ = sink.Close() })

	m := message.AcquireMessage()
	t.Cleanup(m.Release)
	m.SetID("m-1")
	m.SetOperation(hermod.OpCreate)
	m.SetData("name", "ada")

	got, err := sink.WriteAnswer(t.Context(), m)
	if err != nil {
		t.Fatal(err)
	}
	var stored int64
	if err := db.QueryRowContext(t.Context(), fmt.Sprintf("SELECT id FROM %s", table)).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if got["last_insert_id"] != stored {
		t.Errorf("answer = %v, the stored id is %d", got, stored)
	}
	if n, _ := got["rows_affected"].(int64); n < 1 {
		t.Errorf("answer = %v, want rows_affected", got)
	}
}

// A preview runs the real insert in a transaction it rolls back: the answer
// carries the id MySQL generated, and no row is kept.
func TestMySQLPreviewAnswerRollsBack(t *testing.T) {
	dsn, db, table := requireMappedMySQL(t)
	if _, err := db.ExecContext(t.Context(), fmt.Sprintf(
		"CREATE TABLE %s (id BIGINT AUTO_INCREMENT PRIMARY KEY, name VARCHAR(64))", table)); err != nil {
		t.Fatalf("create: %v", err)
	}
	mappings := []sqlutil.ColumnMapping{{SourceField: "$.name", TargetColumn: "name", DataType: "VARCHAR(64)"}}
	sink := NewMySQLSink(dsn, table, mappings, true, "", "", "", "", false, false)
	t.Cleanup(func() { _ = sink.Close() })

	m := message.AcquireMessage()
	t.Cleanup(m.Release)
	m.SetID("m-1")
	m.SetOperation(hermod.OpCreate)
	m.SetData("name", "ada")

	got, err := sink.PreviewAnswer(t.Context(), m)
	if err != nil {
		t.Fatal(err)
	}
	if id, _ := got["last_insert_id"].(int64); id < 1 {
		t.Errorf("answer = %v, want the generated id", got)
	}
	var n int
	if err := db.QueryRowContext(t.Context(), fmt.Sprintf("SELECT count(*) FROM %s", table)).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("%d rows after a preview, want 0", n)
	}
}

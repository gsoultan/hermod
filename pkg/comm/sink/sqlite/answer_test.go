// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package sqlite

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/message"
)

// A SQLite sink that continues after its write passes on what the database
// reported: the row count, and the rowid the insert generated, so a later
// step can store or look up the new row.
func TestWriteAnswerReportsTheRowAndItsID(t *testing.T) {
	snk := NewSQLiteSink(filepath.Join(t.TempDir(), "a.db"), "", nil, true, "hard_delete", "", "", "", false, false)
	t.Cleanup(func() { _ = snk.Close() })

	msg := message.AcquireMessage()
	t.Cleanup(func() { message.ReleaseMessage(msg) })
	msg.SetID("m-1")
	msg.SetOperation(hermod.OpCreate)
	msg.SetTable("orders")
	payload, _ := json.Marshal(map[string]any{"total": 5})
	msg.SetPayload(payload)

	got, err := snk.WriteAnswer(t.Context(), msg)
	if err != nil {
		t.Fatal(err)
	}
	if got["rows_affected"] != int64(1) {
		t.Errorf("rows_affected = %v, answer %v", got["rows_affected"], got)
	}
	if id, _ := got["last_insert_id"].(int64); id < 1 {
		t.Errorf("last_insert_id = %v", got["last_insert_id"])
	}
	if snk.AnswerField() != "row" {
		t.Errorf("AnswerField = %q", snk.AnswerField())
	}
}

// A plain Write reports nothing and is unchanged.
func TestWriteStillWorksWithoutAnAnswer(t *testing.T) {
	snk := NewSQLiteSink(filepath.Join(t.TempDir(), "b.db"), "", nil, true, "hard_delete", "", "", "", false, false)
	t.Cleanup(func() { _ = snk.Close() })
	msg := message.AcquireMessage()
	t.Cleanup(func() { message.ReleaseMessage(msg) })
	msg.SetID("m-1")
	msg.SetOperation(hermod.OpCreate)
	msg.SetTable("orders")
	msg.SetPayload([]byte(`{"total":5}`))
	if err := snk.Write(t.Context(), msg); err != nil {
		t.Fatal(err)
	}
}

// A preview writes in a transaction it rolls back: the answer is what the
// database reported for the real statement, and neither the row nor any
// table the write created is kept.
func TestPreviewAnswerRollsTheWriteBack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.db")
	snk := NewSQLiteSink(path, "", nil, true, "hard_delete", "", "", "", false, false)
	t.Cleanup(func() { _ = snk.Close() })
	write := func(id string, table ...string) hermod.Message {
		msg := message.AcquireMessage()
		t.Cleanup(func() { message.ReleaseMessage(msg) })
		msg.SetID(id)
		msg.SetOperation(hermod.OpCreate)
		msg.SetTable(append(table, "orders")[0])
		msg.SetPayload([]byte(`{"total":5}`))
		return msg
	}
	if err := snk.Write(t.Context(), write("kept")); err != nil {
		t.Fatal(err)
	}

	var p hermod.Sink = snk
	previewer, ok := p.(hermod.PreviewingSink)
	if !ok {
		t.Fatal("the SQLite sink cannot preview its write")
	}
	got, err := previewer.PreviewAnswer(t.Context(), write("previewed"))
	if err != nil {
		t.Fatal(err)
	}
	if got["rows_affected"] != int64(1) {
		t.Errorf("preview answer = %v, want rows_affected 1", got)
	}

	var n int
	if err := snk.db.QueryRowContext(t.Context(), `SELECT count(*) FROM orders`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("%d rows after the preview, want 1: the preview's row was kept", n)
	}

	// SQLite's DDL is transactional: a table the write needs is created and
	// rolled back with it.
	if _, err := previewer.PreviewAnswer(t.Context(), write("x", "not_yet")); err != nil {
		t.Fatalf("preview into a table the write would create: %v", err)
	}
	var tables int
	if err := snk.db.QueryRowContext(t.Context(),
		`SELECT count(*) FROM sqlite_master WHERE name = 'not_yet'`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if tables != 0 {
		t.Error("the preview kept the table it created")
	}
	// Nor does the sink remember it: a real write creates it.
	if err := snk.Write(t.Context(), write("y", "not_yet")); err != nil {
		t.Fatalf("a write after the preview, into the table the preview rolled back: %v", err)
	}
}

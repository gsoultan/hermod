// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package registry

import (
	"context"
	"database/sql"
	"os"
	"testing"

	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/comm/message"
	_ "github.com/gsoultan/hermod/pkg/infra/pgdriver"
)

// Pressing Test on a workflow whose PostgreSQL sink continues after its write
// shows the row the database would store, generated id and defaults
// included, then rolls it back.
func TestAPreviewShowsTheRowAPostgresSinkWouldStore(t *testing.T) {
	dsn := os.Getenv("POSTGRES_DSN")
	if os.Getenv("HERMOD_INTEGRATION") != "1" || dsn == "" {
		t.Skip("integration: set HERMOD_INTEGRATION=1 and POSTGRES_DSN to run")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.ExecContext(t.Context(), `DROP TABLE IF EXISTS preview_receipts;
		CREATE TABLE preview_receipts (id bigserial PRIMARY KEY, order_id text, status text DEFAULT 'queued')`); err != nil {
		t.Fatal(err)
	}

	reg := newSimRegistry(t)
	store, _ := reg.store().(interface {
		CreateSink(ctx context.Context, s storage.Sink) error
	})
	if store == nil {
		t.Fatal("the simulation store cannot create sinks")
	}
	if err := store.CreateSink(t.Context(), storage.Sink{
		ID: "snk-pg", Name: "receipts", Type: "postgres",
		Config: map[string]string{
			"connection_string": dsn, "table": "preview_receipts", "use_existing_table": "true",
			"operation_mode":  "insert",
			"column_mappings": `[{"source_field":"order","target_column":"order_id"}]`,
		},
	}); err != nil {
		t.Fatal(err)
	}
	wf := sendThenStore()
	wf.Nodes[1].RefID = "snk-pg"

	msg := message.AcquireMessage()
	t.Cleanup(msg.Release)
	msg.SetAfter([]byte(`{"order":"A-1"}`))
	steps, err := reg.SimulateWorkflow(t.Context(), wf, SimulationInput{Message: msg})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, s := range steps {
		if s.NodeID != "stored" {
			continue
		}
		found = true
		row, _ := s.Payload["row"].(map[string]any)
		if row["status"] != "queued" || row["id"] == nil || row["order_id"] != "A-1" {
			t.Fatalf("stored payload %v; want the row the database would store", s.Payload)
		}
	}
	if !found {
		t.Fatal("the step after the sink did not run")
	}
	var n int
	if err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM preview_receipts`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("rows %d, err %v; a preview keeps nothing", n, err)
	}
}

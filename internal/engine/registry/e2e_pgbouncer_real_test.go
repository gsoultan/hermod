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
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/gsoultan/hermod/internal/factory"
	"github.com/gsoultan/hermod/internal/storage"
	sqlstorage "github.com/gsoultan/hermod/internal/storage/sql"
	_ "github.com/gsoultan/hermod/pkg/infra/pgdriver"
)

func TestE2E_PgBouncer_Real(t *testing.T) {
	requireIntegrationInfra(t)
	ctx := context.Background()
	// 1. Setup Postgres Storage for Metadata
	metadataDSN := "postgres://postgres:postgres@localhost:5432/hermod_metadata?sslmode=disable"
	db := requireIntegrationDB(t, metadataDSN)
	defer db.Close()

	ms := sqlstorage.NewSQLStorage(db, "pgx", sqlstorage.WithDSN(metadataDSN))
	if err := ms.Init(ctx); err != nil {
		t.Fatalf("Failed to initialize metadata storage: %v", err)
	}
	reg := NewRegistry(ms)

	// 2. Define Source and Sink with PgBouncer markers
	sourceDSN := "postgres://postgres:postgres@localhost:5432/hermod_test_source?sslmode=disable&pgbouncer=true"
	sinkDSN := "postgres://postgres:postgres@localhost:5432/hermod_test_sink?sslmode=disable&pgbouncer=true"

	// Create Source and Sink in storage
	sourceID := "pg-source-pooled"
	src := storage.Source{
		ID:   sourceID,
		Name: "Pooled Source",
		Type: "postgres",
		Config: map[string]string{
			"connection_string": sourceDSN,
			"query":             "SELECT id, name, value FROM test_data WHERE id > $1 ORDER BY id ASC",
			"use_cdc":           "false",
			"poll_interval":     "1s",
		},
	}
	ms.CreateSource(ctx, src)
	defer ms.DeleteSource(ctx, sourceID)

	sinkID := "pg-sink-pooled"
	snk := storage.Sink{
		ID:   sinkID,
		Name: "Pooled Sink",
		Type: "postgres",
		Config: map[string]string{
			"connection_string": sinkDSN,
			"table":             "test_sink",
			"column_mappings":   `[{"source_field": "id", "target_column": "source_id"}, {"source_field": "name", "target_column": "name"}, {"source_field": "value", "target_column": "value"}]`,
		},
	}
	ms.CreateSink(ctx, snk)
	defer ms.DeleteSink(ctx, sinkID)

	// 3. Define Workflow
	wfID := "wf-pgbouncer-e2e"
	wf := storage.Workflow{
		ID:     wfID,
		Name:   "PgBouncer E2E Workflow",
		Active: true,
		Nodes: []storage.WorkflowNode{
			{
				ID:    "src-1",
				Type:  "source",
				RefID: sourceID,
			},
			{
				ID:    "snk-1",
				Type:  "sink",
				RefID: sinkID,
			},
		},
		Edges: []storage.WorkflowEdge{
			{SourceID: "src-1", TargetID: "snk-1"},
		},
	}
	ms.CreateWorkflow(ctx, wf)
	defer ms.DeleteWorkflow(ctx, wfID)

	// 4. Start Workflow and monitor
	var memBefore, memAfter runtime.MemStats
	runtime.ReadMemStats(&memBefore)

	// The workflow's source query reads test_data, so it has to exist before the
	// engine starts rather than being assumed to be lying around from an earlier
	// run on someone's laptop.
	sourceDB := requireIntegrationDB(t, strings.ReplaceAll(sourceDSN, "&pgbouncer=true", ""))
	defer sourceDB.Close()
	seedTestData(t, sourceDB)

	// Three rows that exist before the engine starts. The assertion below wants
	// 3 + 1000, and those three used to be whatever a previous run had left in
	// the table -- so the count was only ever right by luck.
	for i := range 3 {
		if _, err := sourceDB.ExecContext(ctx,
			"INSERT INTO test_data (name, value) VALUES ($1, $2)",
			fmt.Sprintf("baseline_%d", i), i); err != nil {
			t.Fatalf("seeding baseline row %d: %v", i, err)
		}
	}

	err := reg.StartWorkflow(wfID, wf)
	if err != nil {
		t.Fatalf("Failed to start workflow: %v", err)
	}
	defer reg.StopEngine(ctx, wfID)

	// 4.5 High Traffic: Insert 1000 more rows
	for i := range 1000 {
		_, err = sourceDB.Exec("INSERT INTO test_data (name, value) VALUES ($1, $2)", fmt.Sprintf("item_%d", i), i)
		if err != nil {
			t.Fatalf("Failed to insert high traffic data: %v", err)
		}
	}

	// 5. Verify data flow (should process 3 + 1000 items)
	time.Sleep(10 * time.Second)

	// Verify sink table
	// Strip pgbouncer=true for sql.Open which doesn't know about it
	cleanedSinkDSN := strings.ReplaceAll(sinkDSN, "&pgbouncer=true", "")
	cleanedSinkDSN = strings.ReplaceAll(cleanedSinkDSN, "?pgbouncer=true", "")
	sinkDB, err := sql.Open("pgx", cleanedSinkDSN)
	if err != nil {
		t.Fatalf("Failed to open sink DB for verification: %v", err)
	}
	defer sinkDB.Close()

	var count int
	err = sinkDB.QueryRow("SELECT count(*) FROM test_sink").Scan(&count)
	if err != nil {
		t.Fatalf("Failed to query sink table: %v", err)
	}
	if count < 1003 {
		t.Errorf("Expected at least 1003 rows in sink, got %d", count)
	}

	// 6. Performance & Resource Check
	runtime.ReadMemStats(&memAfter)
	var diff int64
	if memAfter.Alloc > memBefore.Alloc {
		diff = int64(memAfter.Alloc - memBefore.Alloc)
	} else {
		diff = -int64(memBefore.Alloc - memAfter.Alloc)
	}
	t.Logf("Memory usage: before=%d KB, after=%d KB, diff=%d KB",
		memBefore.Alloc/1024, memAfter.Alloc/1024, diff/1024)

	// Memory diff should be reasonable (e.g. < 50MB for this small test)
	if diff > 50*1024*1024 {
		t.Errorf("Potential memory leak: memory usage increased by %d bytes", diff)
	}
}

// A connection string that says pgbouncer=true no longer turns CDC away
// before trying. PgBouncer 1.23 and later pass logical replication through,
// so the source tries it and explains an older PgBouncer's refusal instead.
// This test used to expect that up-front refusal. Here the marker points at
// PostgreSQL itself, so replication works and the source is ready.
func TestE2E_CDC_PgBouncerMarkerIsTriedNotRefused(t *testing.T) {
	requireIntegrationInfra(t)
	directDSN := "postgres://postgres:postgres@localhost:5432/hermod_test_source?sslmode=disable"
	db := requireIntegrationDB(t, directDSN)
	defer db.Close()

	const table, pub, slot = "pgbouncer_marker_cdc", "pgbouncer_marker_pub", "pgbouncer_marker_slot"
	for _, q := range []string{
		"DROP PUBLICATION IF EXISTS " + pub,
		"DROP TABLE IF EXISTS " + table,
		"CREATE TABLE " + table + " (id int PRIMARY KEY)",
		"CREATE PUBLICATION " + pub + " FOR TABLE " + table,
	} {
		if _, err := db.ExecContext(t.Context(), q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = db.ExecContext(ctx, "SELECT pg_drop_replication_slot(slot_name) FROM pg_replication_slots WHERE slot_name = $1", slot)
		_, _ = db.ExecContext(ctx, "DROP PUBLICATION IF EXISTS "+pub)
		_, _ = db.ExecContext(ctx, "DROP TABLE IF EXISTS "+table)
	})

	reg := NewRegistry(nil)
	cfg := factory.SourceConfig{
		Type: "postgres",
		Config: map[string]string{
			"connection_string": directDSN + "&pgbouncer=true",
			"use_cdc":           "true",
			"slot_name":         slot,
			"publication_name":  pub,
			"tables":            table,
		},
	}
	if err := reg.TestSource(context.Background(), cfg); err != nil {
		t.Fatalf("TestSource with a pgbouncer=true marker on a direct connection = %v, want nil", err)
	}
}

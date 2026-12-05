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

package sql

import (
	"database/sql"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gsoultan/hermod/internal/storage"
	_ "github.com/gsoultan/hermod/pkg/infra/mysqldriver"
)

// MySQL and MariaDB as Hermod's own platform database.
//
// Neither could be used at all. Init sent the shared DDL unchanged and the
// first table was refused with error 1170 ("BLOB/TEXT column 'id' used in key
// specification without a key length"), so Hermod stopped at start-up. Behind
// that were more: "schemas", "schema" and "key" are reserved words, MySQL has
// no CREATE INDEX IF NOT EXISTS so no index was made, a time left unset was
// refused by MySQL 8's NO_ZERO_DATE, and without parseTime no time could be
// read back. Every other test in this package runs on SQLite, where none of
// that can be seen.
//
// Run it against each engine (a user that may create databases):
//
//	HERMOD_INTEGRATION=1 MYSQL_DSN='root:pw@tcp(127.0.0.1:3306)/' \
//	go test -tags integration ./internal/storage/sql/ -run MySQLPlatform
func TestMySQLPlatformDatabaseStartsAndRoundTrips(t *testing.T) {
	db := mysqlPlatformDB(t)
	ctx := t.Context()

	s := NewSQLStorage(db, "mysql").(*sqlStorage)
	if err := s.Init(ctx); err != nil {
		t.Fatalf("Init on a new database: %v", err)
	}
	// A restart runs Init again over the tables it made.
	if err := NewSQLStorage(db, "mysql").(*sqlStorage).Init(ctx); err != nil {
		t.Fatalf("Init on a database it already set up: %v", err)
	}

	t.Run("every index is made", func(t *testing.T) {
		var n int
		if err := db.QueryRowContext(ctx, "SELECT COUNT(DISTINCT table_name, index_name) FROM information_schema.statistics "+
			"WHERE table_schema = DATABASE() AND index_name LIKE 'idx%'").Scan(&n); err != nil {
			t.Fatal(err)
		}
		// One per CREATE INDEX in Init and prepareVHostRetention, as on SQLite.
		if n < 59 {
			t.Errorf("found %d indexes, want at least 59", n)
		}
	})

	t.Run("a workflow with no creation time saves and reads back", func(t *testing.T) {
		wf := storage.Workflow{ID: "wf-1", Name: "orders", VHost: "default", Nodes: []storage.WorkflowNode{{ID: "n1", Type: "source"}}}
		if err := s.CreateWorkflow(ctx, wf); err != nil {
			t.Fatalf("CreateWorkflow: %v", err)
		}
		got, err := s.GetWorkflow(ctx, "wf-1")
		if err != nil {
			t.Fatalf("GetWorkflow: %v", err)
		}
		if got.Name != "orders" || len(got.Nodes) != 1 {
			t.Errorf("GetWorkflow = %+v", got)
		}
		if err := s.CreateWorkflowVersion(ctx, storage.WorkflowVersion{ID: "v1", WorkflowID: "wf-1", Version: 1}); err != nil {
			t.Fatalf("CreateWorkflowVersion with no time: %v", err)
		}
		if vs, err := s.ListWorkflowVersions(ctx, "wf-1"); err != nil || len(vs) != 1 {
			t.Errorf("ListWorkflowVersions = %d, %v", len(vs), err)
		}
		if _, n, err := s.ListWorkflows(ctx, storage.CommonFilter{Limit: 10, Search: "ORD"}); err != nil || n != 1 {
			t.Errorf("ListWorkflows search = %d, %v", n, err)
		}
	})

	t.Run("times keep their microseconds", func(t *testing.T) {
		at := time.Date(2041, 3, 4, 5, 6, 7, 123456000, time.UTC)
		if err := s.CreateSource(ctx, storage.Source{ID: "src-1", Name: "pg", Type: "postgres", CreatedAt: at}); err != nil {
			t.Fatalf("CreateSource: %v", err)
		}
		got, err := s.GetSource(ctx, "src-1")
		if err != nil {
			t.Fatalf("GetSource: %v", err)
		}
		if !got.CreatedAt.Equal(at) {
			t.Errorf("created_at = %v, want %v", got.CreatedAt, at)
		}
	})

	t.Run("names differing in case are two names", func(t *testing.T) {
		for _, u := range []storage.User{{ID: "u1", Username: "Admin"}, {ID: "u2", Username: "admin"}} {
			if err := s.CreateUser(ctx, u); err != nil {
				t.Fatalf("CreateUser(%s): %v", u.Username, err)
			}
		}
		got, err := s.GetUserByUsername(ctx, "admin")
		if err != nil || got.ID != "u2" {
			t.Errorf("GetUserByUsername(admin) = %q, %v; want u2", got.ID, err)
		}
	})

	t.Run("reserved names: settings, schemas, node state", func(t *testing.T) {
		if err := s.SaveSetting(ctx, "k", "v1"); err != nil {
			t.Fatalf("SaveSetting: %v", err)
		}
		if err := s.SaveSetting(ctx, "k", "v2"); err != nil {
			t.Fatalf("SaveSetting again: %v", err)
		}
		if v, err := s.GetSetting(ctx, "k"); err != nil || v != "v2" {
			t.Errorf("GetSetting = %q, %v", v, err)
		}
		if err := s.CreateSchema(ctx, storage.Schema{ID: "s1", Name: "orders", Version: 1, Type: "json", Content: "{}", CreatedAt: time.Now()}); err != nil {
			t.Fatalf("CreateSchema: %v", err)
		}
		if sc, err := s.GetLatestSchema(ctx, "orders"); err != nil || sc.Version != 1 {
			t.Errorf("GetLatestSchema = %+v, %v", sc, err)
		}
		if err := s.UpdateNodeState(ctx, "wf-1", "n1", map[string]any{"offset": 7}); err != nil {
			t.Fatalf("UpdateNodeState: %v", err)
		}
		if err := s.UpdateNodeState(ctx, "wf-1", "n1", map[string]any{"offset": 8}); err != nil {
			t.Fatalf("UpdateNodeState again: %v", err)
		}
		if st, err := s.GetNodeStates(ctx, "wf-1"); err != nil || fmt.Sprint(st["n1"]) != "map[offset:8]" {
			t.Errorf("GetNodeStates = %v, %v", st, err)
		}
	})

	t.Run("a payload past 64 KiB is kept whole", func(t *testing.T) {
		big := strings.Repeat("x", 200_000)
		wf := storage.Workflow{ID: "wf-big", Name: "big", Nodes: []storage.WorkflowNode{{ID: "n1", Type: "source", Config: map[string]any{"script": big}}}}
		if err := s.CreateWorkflow(ctx, wf); err != nil {
			t.Fatalf("CreateWorkflow: %v", err)
		}
		got, err := s.GetWorkflow(ctx, "wf-big")
		if err != nil {
			t.Fatalf("GetWorkflow: %v", err)
		}
		if script, _ := got.Nodes[0].Config["script"].(string); len(script) != len(big) {
			t.Errorf("script is %d bytes, want %d", len(script), len(big))
		}
	})
}

// mysqlPlatformDB opens a database of its own on the server MYSQL_DSN names,
// through PlatformDSN as Hermod opens it, and drops it afterwards.
func mysqlPlatformDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("MYSQL_DSN")
	if os.Getenv("HERMOD_INTEGRATION") != "1" || dsn == "" {
		t.Skip("integration: set HERMOD_INTEGRATION=1 and MYSQL_DSN to run")
	}
	server := dsn[:strings.LastIndexByte(dsn, '/')+1]
	name := fmt.Sprintf("hermod_it_platform_%d", time.Now().UnixNano())

	admin, err := sql.Open("mysql", server)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = admin.Close() })
	if _, err := admin.ExecContext(t.Context(), "CREATE DATABASE "+name); err != nil {
		t.Fatalf("create database: %v", err)
	}
	t.Cleanup(func() { _, _ = admin.Exec("DROP DATABASE " + name) })

	db, err := sql.Open("mysql", PlatformDSN("mysql", server+name))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

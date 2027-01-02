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

package cdcwatch

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"testing"
	"time"

	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/comm/source/mongodb"
	"github.com/gsoultan/hermod/pkg/comm/source/mysql"
	"github.com/gsoultan/hermod/pkg/comm/source/oracle"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// needEnv names a server of this package's own, not the MYSQL_DSN every other
// package shares: these tests delete its binlog and roll its oplog over, which
// would take the place away from a source test running at the same time. CI runs
// them in a step of their own.
func needEnv(t *testing.T, name string) string {
	t.Helper()
	v := os.Getenv(name)
	if v == "" {
		t.Skipf("%s is not set", name)
	}
	return v
}

// checkPlace is one check of the real database, as the watcher makes it, for
// one stopped flow whose source saved state.
func checkPlace(t *testing.T, typ, driver, conn string, cfg, state map[string]string, at time.Time) Holder {
	t.Helper()
	src := storage.Source{ID: "s", Name: "the-source", Type: typ, Config: cfg, State: state}
	wf := storage.Workflow{ID: "w", Name: "Sync orders", Nodes: []storage.WorkflowNode{{Type: "source", RefID: "s"}}}
	in := Input{Now: at, Owners: OwnersOf(TargetOf(driver, conn), []Located{{Source: src, Driver: driver, ConnStr: conn}}, []storage.Workflow{wf})}
	r, err := checkDatabase(t.Context(), driver, conn, in)
	if err != nil {
		t.Fatal(err)
	}
	if r.Limited != "" {
		t.Fatalf("limited: %s", r.Limited)
	}
	h := holderNamed(t, r, "the-source")
	t.Logf("%s %s left %.0fs: %s", h.State, h.Status, h.LeftSeconds, h.Reason)
	return h
}

// savedState runs a source until ready says it saved a place, and returns it.
func savedState(t *testing.T, src interface {
	GetState() map[string]string
	Close() error
}, read func(ctx context.Context), ready func(map[string]string) bool) map[string]string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	done := make(chan struct{})
	go func() { defer close(done); read(ctx) }()
	defer func() { cancel(); <-done; _ = src.Close() }()
	for ctx.Err() == nil {
		if s := src.GetState(); ready(s) {
			return s
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("the source saved no place")
	return nil
}

func TestMySQLPlaceOnARealServer(t *testing.T) {
	dsn := needEnv(t, "CDCWATCH_MYSQL_DSN")
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	run := func(q string) {
		t.Helper()
		if _, err := db.ExecContext(t.Context(), q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	var keep int64
	if err := db.QueryRowContext(t.Context(), "SELECT @@binlog_expire_logs_seconds").Scan(&keep); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(), "SET GLOBAL binlog_expire_logs_seconds = "+strconv.FormatInt(keep, 10))
	})
	run("SET GLOBAL binlog_expire_logs_seconds = 604800")

	src := mysql.NewMySQLSource(dsn, true)
	state := savedState(t, src, func(ctx context.Context) { _, _ = src.Read(ctx) },
		func(s map[string]string) bool { return s["binlog_file"] != "" })

	now := time.Now()
	// The file being written has no age yet, however long the flow is off.
	wantPlace(t, checkPlace(t, "mysql", "mysql", dsn, nil, state, now.Add(30*24*time.Hour)), StateIdle, StatusOK, false)

	time.Sleep(1100 * time.Millisecond)
	run("FLUSH BINARY LOGS")
	finished := time.Now()
	h := checkPlace(t, "mysql", "mysql", dsn, nil, state, finished.Add(24*time.Hour))
	wantPlace(t, h, StateIdle, StatusOK, false)
	if left := 6 * 24 * 3600.0; h.LeftSeconds < left-120 || h.LeftSeconds > left+120 {
		t.Errorf("left %.0f s, want about %.0f: the file's age was not read from the server", h.LeftSeconds, left)
	}
	wantPlace(t, checkPlace(t, "mysql", "mysql", dsn, nil, state, finished.Add(4*24*time.Hour)), StateAtRisk, StatusWarn, true)
	wantPlace(t, checkPlace(t, "mysql", "mysql", dsn, nil, state, finished.Add(6*24*time.Hour)), StateAtRisk, StatusErr, true)

	current := lastBinlog(t, db)
	run("PURGE BINARY LOGS TO '" + current + "'")
	wantPlace(t, checkPlace(t, "mysql", "mysql", dsn, nil, state, now), StateLost, StatusErr, false)
}

// lastBinlog names the file the server is writing now.
func lastBinlog(t *testing.T, db *sql.DB) string {
	t.Helper()
	files, err := db.QueryContext(t.Context(), "SHOW BINARY LOGS")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = files.Close() }()
	var current string
	for files.Next() {
		var size, enc sql.RawBytes
		if err := files.Scan(&current, &size, &enc); err != nil {
			t.Fatal(err)
		}
	}
	if err := files.Err(); err != nil {
		t.Fatal(err)
	}
	return current
}

func TestMongoPlaceOnARealServer(t *testing.T) {
	uri := needEnv(t, "CDCWATCH_MONGODB_URI")
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("hermod_place_%d", time.Now().UnixNano())
	t.Cleanup(func() {
		_ = client.Database(name).Drop(context.Background())
		_ = client.Disconnect(context.Background())
	})
	insert := func(pad int) {
		t.Helper()
		if _, err := client.Database(name).Collection("c").InsertOne(t.Context(), bson.M{"pad": make([]byte, pad)}); err != nil {
			t.Fatal(err)
		}
	}
	insert(1)
	src := mongodb.NewMongoDBSource(uri, name, "c", true)
	state := savedState(t, src, func(ctx context.Context) {
		go func() {
			time.Sleep(time.Second)
			_, _ = client.Database(name).Collection("c").InsertOne(ctx, bson.M{"n": 1})
		}()
		if msg, err := src.Read(ctx); err == nil {
			_ = src.Ack(ctx, msg)
		}
	}, func(s map[string]string) bool { return s["resume_token"] != "" })

	wantPlace(t, checkPlace(t, "mongodb", "mongodb", uri, nil, state, time.Now()), StateIdle, StatusOK, false)
	o, err := mongodb.ReadOplog(t.Context(), uri)
	if err != nil || o.SizeBytes <= 0 || o.MaxBytes <= 0 || !o.Newest.After(o.Oldest) {
		t.Fatalf("oplog %+v, %v", o, err)
	}
	// Fill the oplog until the place is gone, as a busy server does.
	deadline := time.Now().Add(3 * time.Minute)
	for o.MaxBytes < 64<<20 {
		for range 20 {
			insert(200 << 10)
		}
		if h := checkPlace(t, "mongodb", "mongodb", uri, nil, state, time.Now()); h.State == StateLost {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the oplog was filled for three minutes and the place is still reported as kept")
		}
		time.Sleep(time.Second)
	}
}

func TestMongoThatDoesNotAnswerIsAFailure(t *testing.T) {
	if _, err := checkDatabase(t.Context(), "mongodb", "mongodb://127.0.0.1:1/?serverSelectionTimeoutMS=500", Input{}); err == nil {
		t.Fatal("no error: a server that is down must not read as a missing grant, which would clear a warning")
	}
}

func TestOraclePlaceOnARealServer(t *testing.T) {
	dsn := needEnv(t, "CDCWATCH_ORACLE_DSN")
	db, err := sql.Open("oracle", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	reach, err := oracle.ReadRedoReach(t.Context(), db)
	if err != nil || reach.OldestSCN == 0 || reach.OldestSCN >= reach.CurrentSCN || reach.CurrentAt.IsZero() {
		t.Fatalf("reach %+v, %v", reach, err)
	}
	cfg := map[string]string{"cdc_method": "logminer"}
	at := func(scn uint64) map[string]string {
		return map[string]string{"logminer_scn": strconv.FormatUint(scn, 10)}
	}
	wantPlace(t, checkPlace(t, "oracle", "oracle", dsn, cfg, at(reach.CurrentSCN), time.Now()), StateIdle, StatusOK, false)
	wantPlace(t, checkPlace(t, "oracle", "oracle", dsn, cfg, at(1), time.Now()), StateLost, StatusErr, false)

	cmd, rootDSN := os.Getenv("ORACLE_PURGE_CMD"), os.Getenv("ORACLE_ROOT_DSN")
	if cmd == "" || rootDSN == "" {
		t.Skip("set ORACLE_PURGE_CMD and ORACLE_ROOT_DSN to delete archived redo")
	}
	root, err := sql.Open("oracle", rootDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	for range 5 {
		if _, err := root.ExecContext(t.Context(), "ALTER SYSTEM ARCHIVE LOG CURRENT"); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := exec.CommandContext(t.Context(), "sh", "-c", cmd).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	wantPlace(t, checkPlace(t, "oracle", "oracle", dsn, cfg, at(reach.CurrentSCN), time.Now()), StateLost, StatusErr, false)
}

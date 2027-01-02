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

package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/testutil/faultrelay"
)

// ---------------------------------------------------------------------------
// Data loss under failure, against a real server.
//
// Every test here writes rows it can name, breaks something, and then checks
// one thing: every row reached the sink, or the source said changes are
// missing. Anything else — a row that never arrives while nothing complains —
// is the failure these tests exist to catch.
//
// Hermod runs as a separate process (TestDataLossConsumer, re-executed from the
// test binary) so it can be killed with SIGKILL, the way a crash or an OOM kill
// ends it: no Close, no final confirm, sockets torn down by the kernel. The
// consumer writes each row to a sink table and only then acknowledges it, as
// the engine does, and saves the source's state the way the registry does.
//
// Run with:
//
//	HERMOD_INTEGRATION=1 \
//	POSTGRES_DSN='postgres://postgres@127.0.0.1:5432/postgres?sslmode=disable' \
//	go test -tags=integration -run DataLoss ./pkg/comm/source/postgres/
//
// The server needs wal_level=logical. The slot-invalidation cases also need a
// small max_slot_wal_keep_size (for example 64MB) and are skipped without one.
// ---------------------------------------------------------------------------

const (
	childEnv       = "HERMOD_DATALOSS_CHILD"
	childDSN       = "HERMOD_DATALOSS_DSN"
	childSinkDSN   = "HERMOD_DATALOSS_SINK_DSN"
	childSlot      = "HERMOD_DATALOSS_SLOT"
	childPub       = "HERMOD_DATALOSS_PUB"
	childTable     = "HERMOD_DATALOSS_TABLE"
	childSink      = "HERMOD_DATALOSS_SINK"
	childDir       = "HERMOD_DATALOSS_DIR"
	childLoad      = "HERMOD_DATALOSS_INITIAL_LOAD"
	childAccept    = "HERMOD_DATALOSS_ACCEPT"
	sinkPausedFile = "sink-paused"
	gapFile        = "gap.json"
	readErrFile    = "read-error"
	stateFile      = "state.json"
)

// TestDataLossConsumer is the Hermod process the data-loss tests start and
// kill. It is not a test on its own.
func TestDataLossConsumer(t *testing.T) {
	if os.Getenv(childEnv) != "1" {
		t.Skip("helper process for the data-loss tests")
	}
	dir := os.Getenv(childDir)
	sink, table := os.Getenv(childSink), os.Getenv(childTable)
	// The sink is reached directly, never through the relay: a partition
	// between Hermod and its source says nothing about its sink, and a sink
	// write stuck behind a frozen relay would look like lost data.
	db, err := sql.Open("pgx", os.Getenv(childSinkDSN))
	if err != nil {
		t.Fatal(err)
	}
	src := NewPostgresSource(os.Getenv(childDSN), os.Getenv(childSlot), os.Getenv(childPub),
		[]string{table}, true, "", time.Second)
	src.SetInitialLoad(os.Getenv(childLoad) == "1")
	if accepted := os.Getenv(childAccept); accepted != "" {
		src.SetAcceptedGap(accepted)
	}
	saved := map[string]string{}
	if raw, err := os.ReadFile(filepath.Join(dir, stateFile)); err == nil {
		_ = json.Unmarshal(raw, &saved)
		src.SetState(saved)
	}
	ctx := context.Background()
	// Four workers acknowledge out of order, as the engine's worker pool
	// does: a source that confirms the highest acknowledgement rather than
	// the lowest outstanding one loses what is still in flight on a crash.
	work := make(chan hermod.Message, 64)
	var stateMu sync.Mutex
	for w := range 4 {
		go func() {
			for msg := range work {
				time.Sleep(time.Duration((w*7+int(time.Now().UnixNano()%5))%6) * time.Millisecond)
				for fileExists(filepath.Join(dir, sinkPausedFile)) {
					time.Sleep(50 * time.Millisecond)
				}
				deliver(ctx, db, sink, table, msg)
				if err := src.Ack(ctx, msg); err != nil {
					continue
				}
				stateMu.Lock()
				if state := src.GetState(); state != nil && !mapsEqual(state, saved) {
					raw, _ := json.Marshal(state)
					tmp := filepath.Join(dir, stateFile+".tmp")
					if os.WriteFile(tmp, raw, 0o600) == nil {
						_ = os.Rename(tmp, filepath.Join(dir, stateFile))
						saved = state
					}
				}
				stateMu.Unlock()
			}
		}()
	}
	for {
		msg, err := src.Read(ctx)
		if gap, ok := errors.AsType[*hermod.ChangesMissing](err); ok {
			raw, _ := json.Marshal(gap)
			_ = os.WriteFile(filepath.Join(dir, gapFile), raw, 0o600)
			os.Exit(3)
		}
		if err != nil {
			_ = os.WriteFile(filepath.Join(dir, readErrFile), []byte(err.Error()), 0o600)
			time.Sleep(100 * time.Millisecond)
			continue
		}
		if msg != nil {
			work <- msg
		}
	}
}

// deliver writes a change of the watched table to the sink, retrying until
// it lands: only then may the change be acknowledged.
func deliver(ctx context.Context, db *sql.DB, sink, table string, msg hermod.Message) {
	if strings.Trim(msg.Table(), `"`) != table && !strings.HasSuffix(msg.Table(), "."+table) {
		return
	}
	var row map[string]any
	if err := json.Unmarshal(msg.After(), &row); err != nil || row["id"] == nil {
		return
	}
	for {
		_, err := db.ExecContext(ctx, "INSERT INTO "+sink+" (id) VALUES ($1) ON CONFLICT DO NOTHING", fmt.Sprint(row["id"]))
		if err == nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// lossRig is one isolated data-loss setup: a source table, a sink table, a
// slot and publication, and the Hermod process reading them.
type lossRig struct {
	t      *testing.T
	db     *sql.DB
	dsn    string // what Hermod connects to: the server, or a relay in front of it
	direct string // the server itself, for the sink
	table  string
	sink   string
	slot   string
	pub    string
	dir    string
	load   bool
	accept string

	mu     sync.Mutex
	child  *exec.Cmd
	exited chan struct{}
	nextID atomic.Int64
}

func newLossRig(t *testing.T) *lossRig {
	t.Helper()
	dsn := os.Getenv("POSTGRES_DSN")
	if os.Getenv("HERMOD_INTEGRATION") != "1" || dsn == "" {
		t.Skip("integration: set HERMOD_INTEGRATION=1 and POSTGRES_DSN to run")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open postgres: %v", err)
	}
	if lvl := scalar(t, db, "SELECT current_setting('wal_level')"); lvl != "logical" {
		t.Skipf("wal_level is %q, CDC needs 'logical'", lvl)
	}
	name := strings.ToLower(strings.NewReplacer("/", "_", " ", "_", "-", "_").Replace(t.Name()))
	name = strings.TrimPrefix(name, "testdataloss_")
	if len(name) > 40 {
		name = name[:40]
	}
	r := &lossRig{t: t, db: db, dsn: dsn, direct: dsn, table: "dl_" + name, sink: "dls_" + name,
		slot: "dl_" + name, pub: "dl_" + name, dir: t.TempDir()}
	r.drop()
	mustExec(t, db, fmt.Sprintf(`CREATE TABLE %s (id BIGINT PRIMARY KEY, pad TEXT)`, r.table))
	mustExec(t, db, fmt.Sprintf(`CREATE TABLE %s (id BIGINT PRIMARY KEY)`, r.sink))
	t.Cleanup(func() {
		r.kill()
		r.drop()
		_ = db.Close()
	})
	return r
}

func (r *lossRig) drop() {
	ctx := context.Background()
	for range 50 {
		_, _ = r.db.ExecContext(ctx, `SELECT pg_terminate_backend(active_pid) FROM pg_replication_slots
			WHERE slot_name = $1 AND active_pid IS NOT NULL`, r.slot)
		_, _ = r.db.ExecContext(ctx, `SELECT pg_drop_replication_slot(slot_name) FROM pg_replication_slots
			WHERE slot_name = $1`, r.slot)
		var n int
		_ = r.db.QueryRowContext(ctx, `SELECT count(*) FROM pg_replication_slots WHERE slot_name = $1`, r.slot).Scan(&n)
		if n == 0 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	_, _ = r.db.ExecContext(ctx, "DROP PUBLICATION IF EXISTS "+r.pub)
	_, _ = r.db.ExecContext(ctx, "DROP TABLE IF EXISTS "+r.table)
	_, _ = r.db.ExecContext(ctx, "DROP TABLE IF EXISTS "+r.sink)
}

// dropSlotWhileDown drops the slot after kill, the way a person would. The
// server learns of the killed process's connection on its own time, so its
// walsender can hold the slot for a moment after kill returns, and a drop then
// fails with 55006 (object_in_use). This used to fail the test on a slow
// runner; wait until the slot is inactive instead of dropping straight away.
func (r *lossRig) dropSlotWhileDown() {
	r.t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for scalar(r.t, r.db, "SELECT active FROM pg_replication_slots WHERE slot_name = '"+r.slot+"'") != "false" {
		if time.Now().After(deadline) {
			r.t.Fatalf("slot %s still active 30s after hermod was killed", r.slot)
		}
		time.Sleep(100 * time.Millisecond)
	}
	mustExec(r.t, r.db, `SELECT pg_drop_replication_slot($1)`, r.slot)
}

// start runs Hermod and waits for its slot.
func (r *lossRig) start() {
	r.t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	cmd := exec.CommandContext(context.Background(), os.Args[0], "-test.run=^TestDataLossConsumer$", "-test.v")
	load := "0"
	if r.load {
		load = "1"
	}
	cmd.Env = append(os.Environ(), childEnv+"=1", childDSN+"="+r.dsn, childSinkDSN+"="+r.direct, childSlot+"="+r.slot,
		childPub+"="+r.pub, childTable+"="+r.table, childSink+"="+r.sink, childDir+"="+r.dir,
		childLoad+"="+load, childAccept+"="+r.accept)
	logf, err := os.OpenFile(filepath.Join(r.dir, "hermod.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		r.t.Fatal(err)
	}
	cmd.Stdout, cmd.Stderr = logf, logf
	if err := cmd.Start(); err != nil {
		r.t.Fatalf("start hermod: %v", err)
	}
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); _ = logf.Close(); close(exited) }()
	r.child, r.exited = cmd, exited
}

// waitSlot waits until Hermod holds the slot and the slot captures changes. A
// slot is active during its creation too, but only has a confirmed position once
// that is done; rows committed before then are not streamed.
func (r *lossRig) waitSlot() {
	const within = 30 * time.Second
	r.t.Helper()
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		if scalar(r.t, r.db, "SELECT count(*) FROM pg_replication_slots WHERE slot_name = '"+r.slot+"' AND active AND confirmed_flush_lsn IS NOT NULL") == "1" {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	r.t.Fatalf("hermod did not attach to slot %s within %s\n%s", r.slot, within, r.log())
}

// kill ends Hermod with SIGKILL.
func (r *lossRig) kill() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.child == nil {
		return
	}
	_ = r.child.Process.Signal(syscall.SIGKILL)
	<-r.exited
	r.child = nil
}

func (r *lossRig) log() string {
	raw, _ := os.ReadFile(filepath.Join(r.dir, "hermod.log"))
	if len(raw) > 6000 {
		raw = raw[len(raw)-6000:]
	}
	return string(raw)
}

func (r *lossRig) pauseSink(paused bool) {
	path := filepath.Join(r.dir, sinkPausedFile)
	if paused {
		_ = os.WriteFile(path, nil, 0o600)
		return
	}
	_ = os.Remove(path)
}

// insert writes n rows in one transaction and returns nothing until it commits.
func (r *lossRig) insert(n int) {
	r.t.Helper()
	first := r.nextID.Add(int64(n)) - int64(n) + 1
	mustExec(r.t, r.db, fmt.Sprintf(`INSERT INTO %s SELECT g, 'x' FROM generate_series(%d, %d) g`,
		r.table, first, first+int64(n)-1))
}

// writeContinuously inserts small transactions until stop is closed.
func (r *lossRig) writeContinuously(stop <-chan struct{}) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			case <-time.After(3 * time.Millisecond):
			}
			n := 1 + i%7
			first := r.nextID.Add(int64(n)) - int64(n) + 1
			_, err := r.db.ExecContext(context.Background(),
				fmt.Sprintf(`INSERT INTO %s SELECT g, 'x' FROM generate_series(%d, %d) g`, r.table, first, first+int64(n)-1))
			if err != nil {
				r.t.Errorf("writer: %v", err)
				return
			}
		}
	}()
	return done
}

// missing counts source rows the sink does not have.
func (r *lossRig) missing() int {
	var n int
	err := r.db.QueryRowContext(context.Background(), fmt.Sprintf(
		`SELECT count(*) FROM %s s WHERE NOT EXISTS (SELECT 1 FROM %s k WHERE k.id = s.id)`, r.table, r.sink)).Scan(&n)
	if err != nil {
		r.t.Fatalf("count missing: %v", err)
	}
	return n
}

// expectAllArrive waits for every source row to reach the sink.
func (r *lossRig) expectAllArrive(within time.Duration) {
	r.t.Helper()
	deadline := time.Now().Add(within)
	for {
		n := r.missing()
		if n == 0 {
			r.t.Logf("all %s rows reached the sink", scalar(r.t, r.db, "SELECT count(*) FROM "+r.table))
			return
		}
		if gap := r.gap(); gap != "" {
			r.t.Fatalf("%d rows missing and hermod reported a gap it should not have: %s\n%s", n, gap, r.log())
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("DATA LOSS: %d of %s rows never reached the sink within %s and nothing was reported\n%s",
				n, scalar(r.t, r.db, "SELECT count(*) FROM "+r.table), within, r.log())
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func (r *lossRig) gap() string {
	raw, err := os.ReadFile(filepath.Join(r.dir, gapFile))
	if err != nil {
		return ""
	}
	return string(raw)
}

// expectGap waits for hermod to stop with ChangesMissing.
func (r *lossRig) expectGap(within time.Duration) *hermod.ChangesMissing {
	r.t.Helper()
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		if raw := r.gap(); raw != "" {
			var gap hermod.ChangesMissing
			_ = json.Unmarshal([]byte(raw), &gap)
			r.t.Logf("hermod stopped and reported: %s", gap.Cause)
			return &gap
		}
		time.Sleep(200 * time.Millisecond)
	}
	r.t.Fatalf("SILENT LOSS: changes are gone but hermod did not report it within %s (missing rows: %d)\n%s",
		within, r.missing(), r.log())
	return nil
}

func (r *lossRig) clearGap() { _ = os.Remove(filepath.Join(r.dir, gapFile)) }

// slotKeepLimit returns max_slot_wal_keep_size in bytes, or skips the test.
func (r *lossRig) needSmallWALKeep() {
	r.t.Helper()
	v := scalar(r.t, r.db, "SELECT setting FROM pg_settings WHERE name = 'max_slot_wal_keep_size'")
	mb, _ := strconv.Atoi(v)
	if mb <= 0 || mb > 256 {
		r.t.Skipf("max_slot_wal_keep_size is %s MB; this case needs it small (<= 256MB) to invalidate a slot", v)
	}
}

// pushWAL writes WAL until the slot is invalidated.
func (r *lossRig) pushWALUntilLost(within time.Duration) {
	r.t.Helper()
	mustExec(r.t, r.db, `CREATE TABLE IF NOT EXISTS dl_filler (pad TEXT)`)
	deadline := time.Now().Add(within)
	for {
		status := scalar(r.t, r.db, "SELECT COALESCE(wal_status, 'gone') FROM pg_replication_slots WHERE slot_name = '"+r.slot+"'")
		if status == "lost" || status == "" {
			mustExec(r.t, r.db, `TRUNCATE dl_filler`)
			return
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("could not make PostgreSQL invalidate the slot (wal_status %s)", status)
		}
		mustExec(r.t, r.db, `INSERT INTO dl_filler SELECT repeat('x', 1000) FROM generate_series(1, 5000)`)
		mustExec(r.t, r.db, `SELECT pg_switch_wal()`)
		mustExec(r.t, r.db, `CHECKPOINT`)
	}
}

// ---------------------------------------------------------------------------
// The conditions.
// ---------------------------------------------------------------------------

// Hermod crashes again and again while rows are written.
func TestDataLossHermodKilledRepeatedly(t *testing.T) {
	r := newLossRig(t)
	r.start()
	r.waitSlot()
	stop := make(chan struct{})
	writing := r.writeContinuously(stop)
	for i := range 8 {
		time.Sleep(time.Duration(400+i*250) * time.Millisecond)
		r.kill()
		time.Sleep(time.Duration(i%3) * 300 * time.Millisecond)
		r.start()
	}
	close(stop)
	<-writing
	r.expectAllArrive(90 * time.Second)
}

// TestDataLossRigWaitsForTheSlotToCapture covers the rig itself. PostgreSQL shows
// a slot as active while it is still being created, and a row committed then is
// before the slot's starting point, so it is never streamed. waitSlot used to
// return in that window on a slow runner, and the tests here then reported a
// data loss that Hermod did not cause.
func TestDataLossRigWaitsForTheSlotToCapture(t *testing.T) {
	r := newLossRig(t)
	// Creating a slot waits for every transaction that was already writing.
	tx, err := r.db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(t.Context(), "SELECT pg_current_xact_id()"); err != nil {
		t.Fatalf("assign a transaction id: %v", err)
	}
	r.start()
	release := time.AfterFunc(3*time.Second, func() { _ = tx.Rollback() })
	defer release.Stop()
	r.waitSlot()
	r.insert(1)
	r.expectAllArrive(30 * time.Second)
}

// Hermod crashes while a large transaction is being streamed to it.
func TestDataLossHermodKilledMidTransaction(t *testing.T) {
	r := newLossRig(t)
	r.start()
	r.waitSlot()
	r.insert(1)
	r.expectAllArrive(30 * time.Second)
	r.insert(30000)
	deadline := time.Now().Add(30 * time.Second)
	for r.missing() > 25000 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	r.kill()
	if got := r.missing(); got == 0 {
		t.Log("the whole transaction arrived before the kill; the crash landed after it")
	} else {
		t.Logf("killed with %d of 30001 rows of the transaction not yet in the sink", got)
	}
	r.start()
	r.expectAllArrive(120 * time.Second)
}

// Hermod is down for a long time while writes continue; the slot sits inactive.
func TestDataLossHermodDownWhileWritesContinue(t *testing.T) {
	r := newLossRig(t)
	r.start()
	r.waitSlot()
	r.insert(10)
	r.expectAllArrive(30 * time.Second)
	r.kill()
	for range 20 {
		r.insert(1000)
	}
	time.Sleep(5 * time.Second)
	if active := scalar(t, r.db, "SELECT active FROM pg_replication_slots WHERE slot_name = '"+r.slot+"'"); active != "false" {
		t.Fatalf("slot active = %s while hermod is down", active)
	}
	r.start()
	r.expectAllArrive(120 * time.Second)
}

// The server ends Hermod's replication connection again and again.
func TestDataLossWalsenderTerminated(t *testing.T) {
	r := newLossRig(t)
	r.start()
	r.waitSlot()
	stop := make(chan struct{})
	writing := r.writeContinuously(stop)
	for range 6 {
		time.Sleep(time.Second)
		mustExec(t, r.db, `SELECT pg_terminate_backend(active_pid) FROM pg_replication_slots
			WHERE slot_name = $1 AND active_pid IS NOT NULL`, r.slot)
	}
	close(stop)
	<-writing
	r.expectAllArrive(90 * time.Second)
}

// The sink is down for a while: nothing is acknowledged, then it comes back.
func TestDataLossSinkDownThenBack(t *testing.T) {
	r := newLossRig(t)
	r.start()
	r.waitSlot()
	r.pauseSink(true)
	stop := make(chan struct{})
	writing := r.writeContinuously(stop)
	time.Sleep(4 * time.Second)
	r.kill() // a crash while the sink is down loses nothing either
	r.start()
	time.Sleep(4 * time.Second)
	close(stop)
	<-writing
	r.pauseSink(false)
	r.expectAllArrive(90 * time.Second)
}

// Hermod crashes during the initial load of rows that were already there.
func TestDataLossHermodKilledDuringInitialLoad(t *testing.T) {
	r := newLossRig(t)
	r.load = true
	r.insert(20000)
	r.start()
	deadline := time.Now().Add(30 * time.Second)
	for r.missing() > 15000 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	r.kill()
	t.Logf("killed during the initial load with %d of 20000 rows not yet in the sink", r.missing())
	r.insert(50) // and some changes while it is down
	r.start()
	r.expectAllArrive(120 * time.Second)
}

// The sink is down so long that PostgreSQL invalidates the slot while Hermod
// is connected and streaming.
func TestDataLossSlotInvalidatedWhileStreaming(t *testing.T) {
	r := newLossRig(t)
	r.needSmallWALKeep()
	r.start()
	r.waitSlot()
	r.insert(5)
	r.expectAllArrive(30 * time.Second)
	r.pauseSink(true)
	r.insert(5) // held by the stalled sink, so the slot cannot move past it
	r.pushWALUntilLost(3 * time.Minute)
	r.pauseSink(false)
	r.expectGap(60 * time.Second)
}

// The slot is invalidated while Hermod is down.
func TestDataLossSlotInvalidatedWhileDown(t *testing.T) {
	r := newLossRig(t)
	r.needSmallWALKeep()
	r.start()
	r.waitSlot()
	r.insert(5)
	r.expectAllArrive(30 * time.Second)
	r.kill()
	r.insert(5)
	r.pushWALUntilLost(3 * time.Minute)
	r.start()
	gap := r.expectGap(60 * time.Second)

	// Accepting the gap starts a new slot, and changes after it arrive.
	r.clearGap()
	r.accept = gap.Key()
	r.start()
	r.waitSlot()
	before := r.nextID.Load()
	r.insert(100)
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		if scalar(t, r.db, fmt.Sprintf("SELECT count(*) FROM %s WHERE id > %d", r.sink, before)) == "100" {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("after accepting the gap the new rows did not arrive\n%s", r.log())
}

// Someone drops the slot while Hermod is streaming from it.
func TestDataLossSlotDroppedWhileStreaming(t *testing.T) {
	r := newLossRig(t)
	r.start()
	r.waitSlot()
	r.insert(5)
	r.expectAllArrive(30 * time.Second)
	// The slot can only be dropped while nobody streams from it; a person
	// doing this ends the walsender first, as here.
	deadline := time.Now().Add(30 * time.Second)
	for scalar(t, r.db, "SELECT count(*) FROM pg_replication_slots WHERE slot_name = '"+r.slot+"'") != "0" {
		if time.Now().After(deadline) {
			t.Fatal("could not drop the slot")
		}
		_, _ = r.db.ExecContext(context.Background(), `SELECT pg_terminate_backend(active_pid) FROM pg_replication_slots
			WHERE slot_name = $1 AND active_pid IS NOT NULL`, r.slot)
		_, _ = r.db.ExecContext(context.Background(), `SELECT pg_drop_replication_slot($1)`, r.slot)
	}
	r.insert(5) // written while no slot holds them: these are lost
	r.expectGap(60 * time.Second)
}

// Someone drops the slot while Hermod is down.
func TestDataLossSlotDroppedWhileDown(t *testing.T) {
	r := newLossRig(t)
	r.start()
	r.waitSlot()
	r.insert(5)
	r.expectAllArrive(30 * time.Second)
	r.kill()
	r.dropSlotWhileDown()
	r.insert(5)
	r.start()
	r.expectGap(60 * time.Second)
}

// The slot is dropped while Hermod is down, and Hermod's saved state is gone
// too (a new control-plane database, a restored backup, a new worker).
func TestDataLossSlotDroppedAndHermodStateLost(t *testing.T) {
	r := newLossRig(t)
	r.start()
	r.waitSlot()
	r.insert(5)
	r.expectAllArrive(30 * time.Second)
	r.kill()
	r.dropSlotWhileDown()
	r.insert(5)
	_ = os.Remove(filepath.Join(r.dir, stateFile))
	r.start()
	r.expectGap(60 * time.Second)
}

// Someone removes the table from Hermod's publication while it streams.
func TestDataLossTableRemovedFromPublication(t *testing.T) {
	r := newLossRig(t)
	r.start()
	r.waitSlot()
	r.insert(5)
	r.expectAllArrive(30 * time.Second)
	mustExec(t, r.db, fmt.Sprintf(`ALTER PUBLICATION %s DROP TABLE %s`, r.pub, r.table))
	r.insert(5)
	time.Sleep(2 * time.Second)
	// Whatever brings the table back, the rows written while it was out must
	// arrive or be reported.
	r.kill()
	r.start()
	r.insert(5)
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		if r.missing() == 0 {
			return
		}
		if r.gap() != "" {
			t.Logf("hermod reported: %s", r.gap())
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("SILENT LOSS: %d rows written while the table was out of the publication never arrived and nothing was reported\n%s",
		r.missing(), r.log())
}

// ---------------------------------------------------------------------------
// The network: a relay in front of the server. It can freeze the connections
// it carries (a partition: nothing arrives, nothing is closed, the way a dead
// switch or a dropped VPN looks) while new connections still go through, or
// refuse every connection.
// ---------------------------------------------------------------------------

// withRelay puts a fault relay between Hermod and the server.
func (r *lossRig) withRelay(params map[string]string) *faultrelay.Relay {
	r.t.Helper()
	u, err := url.Parse(r.dsn)
	if err != nil {
		r.t.Fatal(err)
	}
	rl := faultrelay.New(r.t, u.Host)
	u.Host = rl.Addr()
	q := u.Query()
	for k, v := range params {
		q.Set(k, v)
	}
	u.RawQuery = q.Encode()
	r.dsn = u.String()
	return rl
}

// The network between Hermod and the server goes silent: no data, no close.
// The server gives up on its side after wal_sender_timeout; Hermod has to
// notice on its own and connect again.
func TestDataLossNetworkPartition(t *testing.T) {
	r := newLossRig(t)
	rl := r.withRelay(nil)
	r.start()
	r.waitSlot()
	r.insert(5)
	r.expectAllArrive(30 * time.Second)
	rl.Partition()
	r.insert(5)
	r.expectAllArrive(walSenderTimeout(t, r.db)*3 + 60*time.Second)
}

// The same partition with wal_sender_timeout = 0, so the server never gives
// up on the dead walsender either, and the slot stays held by it.
func TestDataLossNetworkPartitionWithoutServerTimeout(t *testing.T) {
	r := newLossRig(t)
	rl := r.withRelay(map[string]string{"options": "-c wal_sender_timeout=0"})
	r.start()
	r.waitSlot()
	r.insert(5)
	r.expectAllArrive(30 * time.Second)
	rl.Partition()
	r.insert(5)
	r.expectAllArrive(7 * time.Minute)
}

// The server cannot be reached at all: the flow must not look healthy.
func TestDataLossReconnectKeepsFailing(t *testing.T) {
	r := newLossRig(t)
	rl := r.withRelay(nil)
	r.start()
	r.waitSlot()
	r.insert(5)
	r.expectAllArrive(30 * time.Second)
	rl.RefuseAll()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		if raw, err := os.ReadFile(filepath.Join(r.dir, readErrFile)); err == nil {
			t.Logf("hermod's read reports the outage: %s", raw)
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("SILENT STALL: hermod could not reach the server for 60s and its read never said so\n%s", r.log())
}

func walSenderTimeout(t *testing.T, db *sql.DB) time.Duration {
	t.Helper()
	ms, _ := strconv.Atoi(scalar(t, db, "SELECT setting FROM pg_settings WHERE name = 'wal_sender_timeout'"))
	return time.Duration(ms) * time.Millisecond
}

// The primary fails over to a standby while Hermod streams, and the slot is
// not on the standby (PostgreSQL before 17 never has it there). Every change
// the old slot held and Hermod had not confirmed is gone.
//
// Needs POSTGRES_STANDBY_DSN: a streaming standby of POSTGRES_DSN that this
// test promotes, so it must be made again before the next run.
func TestDataLossFailoverToStandby(t *testing.T) {
	standby := os.Getenv("POSTGRES_STANDBY_DSN")
	if standby == "" {
		t.Skip("set POSTGRES_STANDBY_DSN to a standby of POSTGRES_DSN to run the failover case")
	}
	sdb, err := sql.Open("pgx", standby)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sdb.Close() })
	if scalar(t, sdb, "SELECT pg_is_in_recovery()") != "true" {
		t.Skip("POSTGRES_STANDBY_DSN is not a standby (already promoted?)")
	}
	r := newLossRig(t)
	rl := r.withRelay(nil)
	r.start()
	r.waitSlot()
	r.insert(5)
	r.expectAllArrive(30 * time.Second)
	r.pauseSink(true) // so the next rows are not confirmed before the switch
	r.insert(5)
	deadline := time.Now().Add(30 * time.Second)
	for scalar(t, sdb, "SELECT count(*) FROM "+r.table) != "10" {
		if time.Now().After(deadline) {
			t.Fatal("the standby did not replay the rows")
		}
		time.Sleep(100 * time.Millisecond)
	}
	mustExec(t, sdb, "SELECT pg_promote()")
	u, err := url.Parse(standby)
	if err != nil {
		t.Fatal(err)
	}
	rl.Retarget(u.Host)
	r.pauseSink(false)
	r.expectGap(90 * time.Second)
}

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
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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
// Data loss under failure, against a real MySQL server.
//
// The same shape as the PostgreSQL suite: Hermod is a separate process killed
// with SIGKILL, four workers acknowledge out of order as the engine does, and
// every test ends with every row in the sink, or the source saying changes
// are missing. MYSQL_DSN is the server; MYSQL_FAILOVER_DSN, when set, is a
// second server with its own binlog that the failover case moves to.
// ---------------------------------------------------------------------------

const (
	myChildEnv = "HERMOD_MYLOSS_CHILD"
	myDSNEnv   = "HERMOD_MYLOSS_DSN"
	myTableEnv = "HERMOD_MYLOSS_TABLE"
	myDirEnv   = "HERMOD_MYLOSS_DIR"
	myLoadEnv  = "HERMOD_MYLOSS_LOAD"
	myPaused   = "sink-paused"
	myGap      = "gap.json"
	myReadErr  = "read-error"
	myState    = "state.json"
)

// TestMyDataLossConsumer is the Hermod process the tests start and kill.
func TestMyDataLossConsumer(t *testing.T) {
	if os.Getenv(myChildEnv) != "1" {
		t.Skip("helper process for the data-loss tests")
	}
	dir, table := os.Getenv(myDirEnv), os.Getenv(myTableEnv)
	sinkDB, err := sql.Open("mysql", os.Getenv("MYSQL_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	src := NewMySQLSource(os.Getenv(myDSNEnv), true)
	if os.Getenv(myLoadEnv) == "1" {
		src.SetInitialLoad(true)
		src.SetTables(table)
	}
	saved := map[string]string{}
	if raw, err := os.ReadFile(filepath.Join(dir, myState)); err == nil {
		_ = json.Unmarshal(raw, &saved)
		src.SetState(saved)
	}
	ctx := context.Background()
	work := make(chan hermod.Message, 64)
	var stateMu sync.Mutex
	for w := range 4 {
		go func() {
			for msg := range work {
				time.Sleep(time.Duration((w*7+int(time.Now().UnixNano()%5))%6) * time.Millisecond)
				for myFileExists(filepath.Join(dir, myPaused)) {
					time.Sleep(50 * time.Millisecond)
				}
				myDeliver(ctx, sinkDB, table, msg)
				if src.Ack(ctx, msg) != nil {
					continue
				}
				stateMu.Lock()
				if state := src.GetState(); state != nil {
					raw, _ := json.Marshal(state)
					tmp := filepath.Join(dir, myState+".tmp")
					if os.WriteFile(tmp, raw, 0o600) == nil {
						_ = os.Rename(tmp, filepath.Join(dir, myState))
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
			_ = os.WriteFile(filepath.Join(dir, myGap), raw, 0o600)
			os.Exit(3)
		}
		if err != nil {
			_ = os.WriteFile(filepath.Join(dir, myReadErr), []byte(err.Error()), 0o600)
			time.Sleep(100 * time.Millisecond)
			continue
		}
		if msg != nil {
			work <- msg
		}
	}
}

func myFileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// myDeliver writes a change of the watched table to the sink table, which
// lives on the first server whichever server Hermod reads.
func myDeliver(ctx context.Context, db *sql.DB, table string, msg hermod.Message) {
	if msg.Table() != table {
		return
	}
	var row map[string]any
	if err := json.Unmarshal(msg.After(), &row); err != nil || row["id"] == nil {
		return
	}
	for {
		_, err := db.ExecContext(ctx, "INSERT IGNORE INTO "+table+"_sink (id) VALUES (?)", fmt.Sprint(row["id"]))
		if err == nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}

type myRig struct {
	t      *testing.T
	db     *sql.DB // the first server: the source table and the sink table
	dsn    string  // what Hermod reads from
	table  string
	dir    string
	load   bool
	mu     sync.Mutex
	child  *exec.Cmd
	exited chan struct{}
	nextID atomic.Int64
}

func newMyRig(t *testing.T) *myRig {
	t.Helper()
	dsn, db, _ := requireMySQL(t)
	table := fmt.Sprintf("dl_%d", time.Now().UnixNano())
	r := &myRig{t: t, db: db, dsn: dsn, table: table, dir: t.TempDir()}
	myExec(t, db, fmt.Sprintf("CREATE TABLE %s (id BIGINT PRIMARY KEY, pad VARCHAR(16))", table))
	myExec(t, db, fmt.Sprintf("CREATE TABLE %s_sink (id BIGINT PRIMARY KEY)", table))
	t.Cleanup(func() {
		r.kill()
		_, _ = db.ExecContext(context.Background(), "DROP TABLE IF EXISTS "+table)
		_, _ = db.ExecContext(context.Background(), "DROP TABLE IF EXISTS "+table+"_sink")
	})
	return r
}

func myExec(t *testing.T, db *sql.DB, q string) {
	t.Helper()
	if _, err := db.ExecContext(context.Background(), q); err != nil {
		t.Fatalf("exec %q: %v", q, err)
	}
}

func (r *myRig) start() {
	r.t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	cmd := exec.CommandContext(context.Background(), os.Args[0], "-test.run=^TestMyDataLossConsumer$", "-test.v")
	load := "0"
	if r.load {
		load = "1"
	}
	cmd.Env = append(os.Environ(), myChildEnv+"=1", myDSNEnv+"="+r.dsn, myTableEnv+"="+r.table,
		myDirEnv+"="+r.dir, myLoadEnv+"="+load)
	logf, err := os.OpenFile(filepath.Join(r.dir, "hermod.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		r.t.Fatal(err)
	}
	cmd.Stdout, cmd.Stderr = logf, logf
	if err := cmd.Start(); err != nil {
		r.t.Fatal(err)
	}
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); _ = logf.Close(); close(exited) }()
	r.child, r.exited = cmd, exited
	time.Sleep(1500 * time.Millisecond) // the reader takes its starting position
}

func (r *myRig) kill() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.child == nil {
		return
	}
	_ = r.child.Process.Signal(syscall.SIGKILL)
	<-r.exited
	r.child = nil
}

func (r *myRig) log() string {
	raw, _ := os.ReadFile(filepath.Join(r.dir, "hermod.log"))
	if len(raw) > 6000 {
		raw = raw[len(raw)-6000:]
	}
	return string(raw)
}

func (r *myRig) insertOn(db *sql.DB, n int) {
	r.t.Helper()
	first := r.nextID.Add(int64(n)) - int64(n) + 1
	vals := make([]string, 0, n)
	for id := first; id < first+int64(n); id++ {
		vals = append(vals, fmt.Sprintf("(%d,'x')", id))
	}
	for i := 0; i < len(vals); i += 2000 {
		end := min(i+2000, len(vals))
		myExec(r.t, db, "INSERT INTO "+r.table+" (id, pad) VALUES "+strings.Join(vals[i:end], ","))
	}
}

func (r *myRig) insert(n int) { r.insertOn(r.db, n) }

// insertTx writes n rows in one transaction.
func (r *myRig) insertTx(n int) {
	r.t.Helper()
	tx, err := r.db.BeginTx(context.Background(), nil)
	if err != nil {
		r.t.Fatal(err)
	}
	first := r.nextID.Add(int64(n)) - int64(n) + 1
	for i := first; i < first+int64(n); i += 500 {
		vals := make([]string, 0, 500)
		for id := i; id < min(i+500, first+int64(n)); id++ {
			vals = append(vals, fmt.Sprintf("(%d,'x')", id))
		}
		if _, err := tx.ExecContext(context.Background(), "INSERT INTO "+r.table+" (id, pad) VALUES "+strings.Join(vals, ",")); err != nil {
			r.t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		r.t.Fatal(err)
	}
}

func (r *myRig) writeContinuously(stop <-chan struct{}) <-chan struct{} {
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
			vals := make([]string, 0, n)
			for id := first; id < first+int64(n); id++ {
				vals = append(vals, fmt.Sprintf("(%d,'x')", id))
			}
			if _, err := r.db.ExecContext(context.Background(), "INSERT INTO "+r.table+" (id, pad) VALUES "+strings.Join(vals, ",")); err != nil {
				r.t.Errorf("writer: %v", err)
				return
			}
		}
	}()
	return done
}

func (r *myRig) missing() int {
	var n int
	if err := r.db.QueryRowContext(context.Background(), fmt.Sprintf(`SELECT count(*) FROM %s s WHERE NOT EXISTS
		(SELECT 1 FROM %s_sink k WHERE k.id = s.id)`, r.table, r.table)).Scan(&n); err != nil {
		r.t.Fatal(err)
	}
	return n
}

func (r *myRig) gap() string {
	raw, _ := os.ReadFile(filepath.Join(r.dir, myGap))
	return string(raw)
}

func (r *myRig) expectAllArrive(within time.Duration) {
	r.t.Helper()
	deadline := time.Now().Add(within)
	for {
		n := r.missing()
		if n == 0 {
			r.t.Logf("all %d rows reached the sink", r.nextID.Load())
			return
		}
		if g := r.gap(); g != "" {
			r.t.Fatalf("%d rows missing and hermod reported a gap it should not have: %s\n%s", n, g, r.log())
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("DATA LOSS: %d rows never reached the sink within %s and nothing was reported\n%s", n, within, r.log())
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func (r *myRig) expectGap(within time.Duration) {
	r.t.Helper()
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		if g := r.gap(); g != "" {
			var gap hermod.ChangesMissing
			_ = json.Unmarshal([]byte(g), &gap)
			r.t.Logf("hermod stopped and reported: %s", gap.Cause)
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	r.t.Fatalf("SILENT LOSS: changes are gone but hermod did not report it within %s (missing rows: %d)\n%s",
		within, r.missing(), r.log())
}

func (r *myRig) purgeAll() {
	r.t.Helper()
	myExec(r.t, r.db, "FLUSH BINARY LOGS")
	var file string
	var pos int64
	var a, b, c any
	// SHOW BINARY LOG STATUS from 8.2; 8.4 removed SHOW MASTER STATUS.
	err := r.db.QueryRowContext(context.Background(), "SHOW BINARY LOG STATUS").Scan(&file, &pos, &a, &b, &c)
	if err != nil {
		err = r.db.QueryRowContext(context.Background(), "SHOW MASTER STATUS").Scan(&file, &pos, &a, &b, &c)
	}
	if err != nil {
		r.t.Fatal(err)
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		myExec(r.t, r.db, "PURGE BINARY LOGS TO '"+file+"'")
		oldest, _ := oldestBinlog(context.Background(), r.db)
		if oldest == file {
			return
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("the server keeps %s after purging to %s", oldest, file)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// dsnAddr is the host:port of a "user@tcp(host:port)/db" DSN.
func dsnAddr(t *testing.T, dsn string) string {
	t.Helper()
	_, rest, ok := strings.Cut(dsn, "tcp(")
	addr, _, ok2 := strings.Cut(rest, ")")
	if !ok || !ok2 {
		t.Fatalf("MYSQL_DSN %q is not user@tcp(host:port)/db", dsn)
	}
	return addr
}

func (r *myRig) withRelay() *faultrelay.Relay {
	r.t.Helper()
	addr := dsnAddr(r.t, r.dsn)
	rl := faultrelay.New(r.t, addr)
	r.dsn = strings.Replace(r.dsn, "tcp("+addr+")", "tcp("+rl.Addr()+")", 1)
	return rl
}

// ---------------------------------------------------------------------------

func TestMyDataLossHermodKilledRepeatedly(t *testing.T) {
	r := newMyRig(t)
	r.start()
	stop := make(chan struct{})
	writing := r.writeContinuously(stop)
	for i := range 8 {
		time.Sleep(time.Duration(400+i*250) * time.Millisecond)
		r.kill()
		r.start()
	}
	close(stop)
	<-writing
	r.expectAllArrive(90 * time.Second)
}

func TestMyDataLossHermodKilledMidTransaction(t *testing.T) {
	r := newMyRig(t)
	r.start()
	r.insert(1)
	r.expectAllArrive(30 * time.Second)
	r.insertTx(30000)
	deadline := time.Now().Add(30 * time.Second)
	for r.missing() > 25000 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	r.kill()
	t.Logf("killed with %d of 30001 rows not yet in the sink", r.missing())
	r.start()
	r.expectAllArrive(120 * time.Second)
}

func TestMyDataLossHermodDownWhileWritesContinue(t *testing.T) {
	r := newMyRig(t)
	r.start()
	r.insert(10)
	r.expectAllArrive(30 * time.Second)
	r.kill()
	r.insert(20000)
	r.start()
	r.expectAllArrive(120 * time.Second)
}

func TestMyDataLossConnectionCutRepeatedly(t *testing.T) {
	r := newMyRig(t)
	rl := r.withRelay()
	r.start()
	stop := make(chan struct{})
	writing := r.writeContinuously(stop)
	for range 6 {
		time.Sleep(time.Second)
		rl.Cut()
	}
	close(stop)
	<-writing
	r.expectAllArrive(90 * time.Second)
}

func TestMyDataLossHermodKilledDuringInitialLoad(t *testing.T) {
	r := newMyRig(t)
	r.load = true
	r.insert(20000)
	r.start()
	deadline := time.Now().Add(30 * time.Second)
	for r.missing() > 15000 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	r.kill()
	t.Logf("killed during the initial load with %d of 20000 rows not yet in the sink", r.missing())
	r.insert(50)
	r.start()
	r.expectAllArrive(120 * time.Second)
}

func TestMyDataLossBinlogPurgedWhileDown(t *testing.T) {
	r := newMyRig(t)
	r.start()
	r.insert(5)
	r.expectAllArrive(30 * time.Second)
	r.kill()
	r.insert(5)
	r.purgeAll()
	r.start()
	r.expectGap(60 * time.Second)
}

// The connection drops and, before Hermod is back on, the binlog it was
// reading is purged.
func TestMyDataLossBinlogPurgedDuringOutage(t *testing.T) {
	r := newMyRig(t)
	rl := r.withRelay()
	r.start()
	r.insert(5)
	r.expectAllArrive(30 * time.Second)
	rl.RefuseAll()
	r.insert(5)
	r.purgeAll()
	rl.Accept()
	r.expectGap(90 * time.Second)
}

// The address Hermod reads moves to another server (a failover behind a
// virtual IP or DNS name) while Hermod is connected.
func TestMyDataLossFailoverWhileStreaming(t *testing.T) {
	other := os.Getenv("MYSQL_FAILOVER_DSN")
	if other == "" {
		t.Skip("set MYSQL_FAILOVER_DSN to a second server to run the failover case")
	}
	r := newMyRig(t)
	rl := r.withRelay()
	r.start()
	r.insert(5)
	r.expectAllArrive(30 * time.Second)
	r.insert(5) // on the old server only: a failover without them loses them
	rl.Retarget(dsnAddr(t, other))
	r.expectGap(90 * time.Second)
}

// A partition: the connection goes silent and nothing closes it.
func TestMyDataLossNetworkPartition(t *testing.T) {
	r := newMyRig(t)
	rl := r.withRelay()
	r.start()
	r.insert(5)
	r.expectAllArrive(30 * time.Second)
	rl.Partition()
	r.insert(5)
	r.expectAllArrive(3 * time.Minute)
}

// The server cannot be reached at all: the flow must not look healthy.
func TestMyDataLossReconnectKeepsFailing(t *testing.T) {
	r := newMyRig(t)
	rl := r.withRelay()
	r.start()
	r.insert(5)
	r.expectAllArrive(30 * time.Second)
	rl.RefuseAll()
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		if raw, err := os.ReadFile(filepath.Join(r.dir, myReadErr)); err == nil {
			t.Logf("hermod's read reports the outage: %s", raw)
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("SILENT STALL: hermod could not reach the server for 90s and its read never said so\n%s", r.log())
}

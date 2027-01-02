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
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/testutil/faultrelay"
)

// ---------------------------------------------------------------------------
// Failover by GTID, between two real servers replicating from one another.
//
// MYSQL_GTID_DSN is the primary and MYSQL_GTID_REPLICA_DSN its replica; the
// tests turn GTIDs on and set the replication up themselves, and reset both
// servers' binary logs, so neither may be a server anything else uses.
// MYSQL_GTID_REPLICA_SOURCE is the primary's host:port as the replica sees it
// (the DSN's own when unset). The sink stays on MYSQL_DSN, a third server.
// ---------------------------------------------------------------------------

type gtidRig struct {
	*myRig
	primary, replica *sql.DB
	replicaDSN       string
	relay            *faultrelay.Relay
}

func newGTIDRig(t *testing.T) *gtidRig {
	t.Helper()
	dsn, replicaDSN := os.Getenv("MYSQL_GTID_DSN"), os.Getenv("MYSQL_GTID_REPLICA_DSN")
	if dsn == "" || replicaDSN == "" {
		t.Skip("set MYSQL_GTID_DSN and MYSQL_GTID_REPLICA_DSN to two servers of their own to run the GTID failover cases")
	}
	r := &gtidRig{myRig: newMyRig(t), replicaDSN: replicaDSN}
	r.primary, r.replica = openMySQL(t, dsn), openMySQL(t, replicaDSN)
	source := os.Getenv("MYSQL_GTID_REPLICA_SOURCE")
	if source == "" {
		source = dsnAddr(t, dsn)
	}
	replicate(t, r.primary, r.replica, source)
	myExec(t, r.primary, fmt.Sprintf("CREATE TABLE %s (id BIGINT PRIMARY KEY, pad VARCHAR(16))", r.table))
	r.dsn = dsn
	r.relay = r.withRelay()
	return r
}

func openMySQL(t *testing.T, dsn string) *sql.DB {
	t.Helper()
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// replicate makes replica follow primary by GTID, both with fresh histories.
func replicate(t *testing.T, primary, replica *sql.DB, source string) {
	t.Helper()
	host, port := splitAddr(t, source)
	_, _ = replica.ExecContext(t.Context(), "STOP REPLICA")
	myExec(t, replica, "RESET REPLICA ALL")
	for i, db := range []*sql.DB{primary, replica} {
		var mode string
		if err := db.QueryRowContext(t.Context(), "SELECT @@GLOBAL.gtid_mode").Scan(&mode); err != nil {
			t.Fatal(err)
		}
		if mode != "ON" {
			myExec(t, db, "SET GLOBAL enforce_gtid_consistency = ON")
			for _, m := range []string{"OFF_PERMISSIVE", "ON_PERMISSIVE", "ON"} {
				myExec(t, db, "SET GLOBAL gtid_mode = "+m)
			}
		}
		myExec(t, db, fmt.Sprintf("SET GLOBAL server_id = %d", 101+i))
		myExec(t, db, "RESET BINARY LOGS AND GTIDS")
	}
	myExec(t, replica, fmt.Sprintf("CHANGE REPLICATION SOURCE TO SOURCE_HOST='%s', SOURCE_PORT=%s, "+
		"SOURCE_USER='root', SOURCE_PASSWORD='root', SOURCE_AUTO_POSITION=1, GET_SOURCE_PUBLIC_KEY=1", host, port))
	myExec(t, replica, "START REPLICA")
}

// caughtUp waits until the replica has applied all the primary has.
func (r *gtidRig) caughtUp() {
	r.t.Helper()
	var set string
	if err := r.primary.QueryRowContext(r.t.Context(), "SELECT @@GLOBAL.gtid_executed").Scan(&set); err != nil {
		r.t.Fatal(err)
	}
	var timedOut int
	if err := r.replica.QueryRowContext(r.t.Context(), "SELECT WAIT_FOR_EXECUTED_GTID_SET(?, 30)", set).Scan(&timedOut); err != nil || timedOut != 0 {
		r.t.Fatalf("the replica did not catch up: %v %v", timedOut, err)
	}
}

func (r *gtidRig) failOver() { r.relay.Retarget(dsnAddr(r.t, r.replicaDSN)) }

// expectRows waits until the sink holds want rows.
func (r *gtidRig) expectRows(want int, within time.Duration) {
	r.t.Helper()
	deadline := time.Now().Add(within)
	for {
		var n int
		if err := r.db.QueryRowContext(r.t.Context(), "SELECT count(*) FROM "+r.table+"_sink").Scan(&n); err != nil {
			r.t.Fatal(err)
		}
		if n == want {
			return
		}
		if g := r.gap(); g != "" {
			r.t.Fatalf("%d of %d rows in the sink, and hermod stopped with a gap: %s\n%s", n, want, g, r.log())
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("%d of %d rows reached the sink within %s\n%s", n, want, within, r.log())
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// The case GTIDs are for: the address moves to a replica that has everything,
// with changes Hermod had not read yet, and the flow goes on.
func TestGTIDFailoverWhileStreaming(t *testing.T) {
	r := newGTIDRig(t)
	r.start()
	r.insertOn(r.primary, 50)
	r.expectRows(50, 30*time.Second)
	r.relay.RefuseAll()
	r.insertOn(r.primary, 500) // not read from the old primary
	r.caughtUp()
	myExec(t, r.replica, "STOP REPLICA")
	r.failOver()
	r.relay.Accept()
	r.insertOn(r.replica, 20)
	r.expectRows(570, 90*time.Second)
}

func TestGTIDFailoverWhileHermodIsDown(t *testing.T) {
	r := newGTIDRig(t)
	r.start()
	stop := make(chan struct{})
	writing := make(chan struct{})
	go func() {
		defer close(writing)
		for {
			select {
			case <-stop:
				return
			case <-time.After(3 * time.Millisecond):
				r.insertOn(r.primary, 2)
			}
		}
	}()
	time.Sleep(2 * time.Second)
	r.kill() // with rows in flight, acknowledged out of order
	time.Sleep(500 * time.Millisecond)
	close(stop)
	<-writing
	r.caughtUp()
	myExec(t, r.replica, "STOP REPLICA")
	r.failOver()
	r.insertOn(r.replica, 20)
	r.start()
	r.expectRows(int(r.nextID.Load()), 90*time.Second)
}

// The address moves before the replica has caught up: what it applies later
// still arrives.
func TestGTIDFailoverToAReplicaThatIsBehind(t *testing.T) {
	r := newGTIDRig(t)
	r.start()
	r.insertOn(r.primary, 10)
	r.expectRows(10, 30*time.Second)
	r.caughtUp()
	myExec(t, r.replica, "STOP REPLICA")
	r.insertOn(r.primary, 10) // read by Hermod, not by the replica
	r.expectRows(20, 30*time.Second)
	r.relay.RefuseAll()
	r.insertOn(r.primary, 10) // read by neither
	r.failOver()
	r.relay.Accept()
	r.insertOn(r.replica, 5)
	r.expectRows(25, 60*time.Second)
	myExec(t, r.replica, "START REPLICA")
	r.expectRows(35, 60*time.Second)
}

// The new primary purged changes Hermod never read: stop and say so, and go
// on from the oldest it keeps once a person accepts it.
func TestGTIDFailoverToAServerThatPurgedUnreadChanges(t *testing.T) {
	r := newGTIDRig(t)
	r.start()
	r.insertOn(r.primary, 5)
	r.expectRows(5, 30*time.Second)
	r.kill()
	r.insertOn(r.primary, 5)
	r.caughtUp()
	r.purge(r.replica)
	r.insertOn(r.primary, 5)
	r.caughtUp()
	r.failOver()
	r.start()
	r.expectGap(60 * time.Second)

	src := NewMySQLSource(r.replicaDSN, true)
	src.SetState(r.savedState())
	t.Cleanup(func() { _ = src.Close() })
	_, err := src.Read(t.Context())
	gap, ok := errors.AsType[*hermod.ChangesMissing](err)
	if !ok {
		t.Fatalf("read = %v, want a gap", err)
	}
	src.SetAcceptedGap(gap.Key())
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	rows := readOurRows(ctx, src, r.table, 5)
	if len(rows) != 5 || fmt.Sprint(rows[0]["id"]) != "11" {
		t.Errorf("after accepting %s: %v, want rows 11 to 15", gap.Key(), rows)
	}
}

// A state saved before GTIDs were kept gains them, and fails over after.
func TestAStateWithoutGTIDsGainsThem(t *testing.T) {
	r := newGTIDRig(t)
	r.start()
	r.insertOn(r.primary, 5)
	r.expectRows(5, 30*time.Second)
	r.kill()
	state := r.savedState()
	delete(state, "gtid_set")
	r.saveState(state)
	r.insertOn(r.primary, 200)
	r.start()
	r.insertOn(r.primary, 5)
	r.expectRows(210, 60*time.Second)
	r.caughtUp()
	r.failOver()
	r.insertOn(r.replica, 5)
	r.expectRows(215, 60*time.Second)
}

// Compressed transactions and savepoints are the two event shapes whose
// commit canal reports differently.
func TestGTIDFailoverWithCompressionAndSavepoints(t *testing.T) {
	r := newGTIDRig(t)
	r.start()
	for _, compress := range []string{"ON", "OFF"} {
		conn, err := r.primary.Conn(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for _, q := range []string{
			"SET SESSION binlog_transaction_compression = " + compress, "BEGIN",
			r.insertSQL(), "SAVEPOINT a", r.insertSQL(), "SAVEPOINT b", r.insertSQL(), "COMMIT",
		} {
			if _, err := conn.ExecContext(t.Context(), q); err != nil {
				t.Fatalf("%s: %v", q, err)
			}
		}
		_ = conn.Close()
	}
	r.expectRows(6, 30*time.Second)
	time.Sleep(time.Second)
	r.kill()
	var executed string
	if err := r.primary.QueryRowContext(t.Context(), "SELECT @@GLOBAL.gtid_executed").Scan(&executed); err != nil {
		t.Fatal(err)
	}
	if got := r.savedState()["gtid_set"]; got != executed {
		t.Errorf("saved GTIDs %q after reading everything, want %q", got, executed)
	}
	r.caughtUp()
	r.failOver()
	r.insertOn(r.replica, 1)
	r.start()
	r.expectRows(7, 60*time.Second)
}

func (r *gtidRig) insertSQL() string {
	return fmt.Sprintf("INSERT INTO %s (id, pad) VALUES (%d, 'x')", r.table, r.nextID.Add(1))
}

func (r *gtidRig) purge(db *sql.DB) {
	r.t.Helper()
	old := r.db
	r.db = db
	r.purgeAll()
	r.db = old
}

func (r *gtidRig) savedState() map[string]string {
	r.t.Helper()
	state := map[string]string{}
	raw, err := os.ReadFile(filepath.Join(r.dir, myState))
	if err == nil {
		err = json.Unmarshal(raw, &state)
	}
	if err != nil {
		r.t.Fatal(err)
	}
	return state
}

func (r *gtidRig) saveState(state map[string]string) {
	r.t.Helper()
	raw, err := json.Marshal(state)
	if err == nil {
		err = os.WriteFile(filepath.Join(r.dir, myState), raw, 0o600)
	}
	if err != nil {
		r.t.Fatal(err)
	}
}

func splitAddr(t *testing.T, addr string) (host, port string) {
	t.Helper()
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	return host, port
}

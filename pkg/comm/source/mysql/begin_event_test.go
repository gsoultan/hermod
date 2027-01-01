// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package mysql

import (
	"sync"
	"testing"

	"github.com/go-mysql-org/go-mysql/mysql"
	"github.com/go-mysql-org/go-mysql/replication"
)

// canal reports the BEGIN of a transaction as a synced position, and it is
// not one: resuming there starts inside the transaction, past its GTID. Found
// by TestBinlogPositionAdvancesOnAckNotOnRead, where the saved position moved
// to the BEGIN of a row that was read and never acknowledged.
func TestTheBeginOfATransactionIsNotAResumePoint(t *testing.T) {
	m := NewMySQLSource("root@tcp(127.0.0.1:1)/x", true)
	h := &mysqlEventHandler{source: m}
	query := &replication.EventHeader{EventType: replication.QUERY_EVENT}
	xid := &replication.EventHeader{EventType: replication.XID_EVENT}

	if err := h.OnPosSynced(xid, mysql.Position{Name: "binlog.000001", Pos: 100}, nil, false); err != nil {
		t.Fatal(err)
	}
	if err := h.OnGTID(&replication.EventHeader{EventType: replication.GTID_EVENT}, nil); err != nil {
		t.Fatal(err)
	}
	if err := h.OnPosSynced(query, mysql.Position{Name: "binlog.000001", Pos: 180}, nil, false); err != nil {
		t.Fatal(err)
	}
	if got := m.ackedPos.Pos; got != 100 {
		t.Fatalf("resume position %d after a BEGIN, want 100: the BEGIN at 180 is inside the transaction", got)
	}

	// A DDL after a GTID is a statement of its own, and is a resume point.
	_ = h.OnGTID(&replication.EventHeader{EventType: replication.GTID_EVENT}, nil)
	_ = h.OnPosSynced(query, mysql.Position{Name: "binlog.000001", Pos: 300}, nil, true)
	if got := m.ackedPos.Pos; got != 300 {
		t.Fatalf("resume position %d after a DDL, want 300", got)
	}
}

// Closing canal reports the position it stopped at, with no header and forced.
// Stopped inside a transaction that is the BEGIN again, and it was taken as a
// resume point because nothing marked it as one.
func TestClosingInsideATransactionDoesNotMoveTheResumePoint(t *testing.T) {
	m := NewMySQLSource("root@tcp(127.0.0.1:1)/x", true)
	h := &mysqlEventHandler{source: m}
	commit := mysql.Position{Name: "binlog.000001", Pos: 100}
	begin := mysql.Position{Name: "binlog.000001", Pos: 180}

	_ = h.OnPosSynced(&replication.EventHeader{EventType: replication.XID_EVENT}, commit, nil, false)
	_ = h.OnGTID(&replication.EventHeader{EventType: replication.GTID_EVENT}, nil)
	_ = h.OnPosSynced(&replication.EventHeader{EventType: replication.QUERY_EVENT}, begin, nil, false)

	// What canal.Close sends.
	if err := h.OnPosSynced(nil, begin, nil, true); err != nil {
		t.Fatal(err)
	}
	if got := m.ackedPos; got != commit {
		t.Fatalf("resume position %v after closing inside a transaction, want %v", got, commit)
	}
}

// canal.Close makes that report on the closing goroutine without waiting for
// the reader's, so it must not touch what belongs to the reader. Under -race
// this failed on the opened flag, as TestChangesDuringDowntimeAreDeliveredAfterRestart
// did now and then in CI.
func TestClosingDoesNotRaceTheReader(t *testing.T) {
	m := NewMySQLSource("root@tcp(127.0.0.1:1)/x", true)
	h := &mysqlEventHandler{source: m}
	pos := mysql.Position{Name: "binlog.000001", Pos: 100}

	var wg sync.WaitGroup
	wg.Go(func() {
		for range 100 {
			_ = h.OnGTID(&replication.EventHeader{EventType: replication.GTID_EVENT}, nil)
			_ = h.OnPosSynced(&replication.EventHeader{EventType: replication.QUERY_EVENT}, pos, nil, false)
			_ = h.OnPosSynced(&replication.EventHeader{EventType: replication.XID_EVENT}, pos, nil, false)
		}
	})
	wg.Go(func() {
		for range 100 {
			_ = h.OnPosSynced(nil, pos, nil, true)
		}
	})
	wg.Wait()
}

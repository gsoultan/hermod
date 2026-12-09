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
	"testing"

	"github.com/go-mysql-org/go-mysql/mysql"
)

// The resume position used to be the end of the highest acknowledged row's
// event: out-of-order acks ran it past rows still in flight, the rows sharing
// that event were passed over, and the position sat inside a transaction where
// the server cannot resume. A kill under load lost rows. Only a synced
// position, with every row before it acknowledged, may be resumed from.
func TestAckQueueResumesOnlyPastWhatIsAcknowledged(t *testing.T) {
	var q ackQueue
	commit1 := mysql.Position{Name: "binlog.000001", Pos: 500}
	commit2 := mysql.Position{Name: "binlog.000001", Pos: 900}

	a, b := q.emit(), q.emit() // one transaction, two rows
	q.synced(commit1)
	c := q.emit() // the next transaction
	q.synced(commit2)

	if _, ok := q.ack(c); ok {
		t.Fatal("acknowledging a later row moved the position past rows still in flight")
	}
	if _, ok := q.ack(b); ok {
		t.Fatal("acknowledging one row of a transaction moved the position past its other row")
	}
	pos, ok := q.ack(a)
	if !ok || pos != commit2 {
		t.Fatalf("with every row acknowledged the position is %v, %v; want %v", pos, ok, commit2)
	}
}

func TestAckQueueStopsAtTheFirstOutstandingRow(t *testing.T) {
	var q ackQueue
	commit1 := mysql.Position{Name: "binlog.000001", Pos: 500}
	a := q.emit()
	q.synced(commit1)
	b := q.emit()
	q.synced(mysql.Position{Name: "binlog.000001", Pos: 900})

	pos, ok := q.ack(a)
	if !ok || pos != commit1 {
		t.Fatalf("position = %v, %v; want %v", pos, ok, commit1)
	}
	if _, ok := q.ack(a); ok {
		t.Fatal("a second ack of the same row moved the position")
	}
	_ = b
	if len(q.points) != 1 {
		t.Fatalf("the commit after the outstanding row must wait: %v", q.points)
	}
}

func TestAckQueueAPositionWithNoRowsIsSafeAtOnce(t *testing.T) {
	var q ackQueue
	q.synced(mysql.Position{Name: "binlog.000002", Pos: 4})
	pos, ok := q.advance()
	if !ok || pos.Name != "binlog.000002" {
		t.Fatalf("a rotation with nothing in flight must be safe at once: %v, %v", pos, ok)
	}
}

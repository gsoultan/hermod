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

import "github.com/go-mysql-org/go-mysql/mysql"

// ackQueue turns acknowledgements, which arrive out of order, into the binlog
// position a restart may resume from.
//
// The source used to resume from the highest position any acknowledged row
// carried: the end of that row's event. Three things were wrong with it, and
// each lost rows on a crash. The engine acknowledges out of order, so the
// highest position ran ahead of rows still in flight. One event holds many
// rows, all with the same end position, so acknowledging the first of them
// passed over the rest. And the end of a row event is inside a transaction,
// where the server cannot resume a reader: the event after it needs a table
// map that came before.
//
// A position is now only ever one canal synced (a commit, a rotation, a
// statement), and it is taken only once every row emitted before it is
// acknowledged. Rows emitted after it come again on a restart: at least once,
// never lost.
type ackQueue struct {
	// base is the sequence of the oldest row not yet acknowledged; acked holds
	// the rows from base on, true once acknowledged.
	base  uint64
	acked []bool
	// points are synced positions not yet safe, in order, each with the number
	// of rows emitted before it.
	points []ackPoint
	// executed is every transaction whose rows are all acknowledged, as GTIDs;
	// nil when the server is not followed by GTID. It outlives a reader.
	executed *mysql.MysqlGTIDSet
}

// ackPoint is a position, the end of a transaction, or both.
type ackPoint struct {
	upto uint64
	pos  mysql.Position
	tx   gtid
}

// emit registers a row and returns its sequence.
func (q *ackQueue) emit() uint64 {
	q.acked = append(q.acked, false)
	return q.base + uint64(len(q.acked)) - 1
}

// synced records a position every row emitted so far precedes.
func (q *ackQueue) synced(pos mysql.Position) {
	q.points = append(q.points, ackPoint{upto: q.base + uint64(len(q.acked)), pos: pos})
}

// finished records that transaction tx is over: every row of it was emitted.
func (q *ackQueue) finished(tx gtid) {
	if tx.gno != 0 && q.executed != nil {
		q.points = append(q.points, ackPoint{upto: q.base + uint64(len(q.acked)), tx: tx})
	}
}

// ack marks a row acknowledged and returns the newest position now safe to
// resume from, if any became safe.
func (q *ackQueue) ack(seq uint64) (mysql.Position, bool) {
	if seq < q.base || seq-q.base >= uint64(len(q.acked)) {
		return mysql.Position{}, false
	}
	q.acked[seq-q.base] = true
	return q.advance()
}

// advance drops the acknowledged prefix and pops the positions it covers.
func (q *ackQueue) advance() (mysql.Position, bool) {
	n := 0
	for n < len(q.acked) && q.acked[n] {
		n++
	}
	if n > 0 {
		q.acked = append(q.acked[:0], q.acked[n:]...)
		q.base += uint64(n)
	}
	var safe mysql.Position
	found := false
	i := 0
	for i < len(q.points) && q.points[i].upto <= q.base {
		p := q.points[i]
		if p.tx.gno != 0 && q.executed != nil {
			q.executed.AddGTID(p.tx.sid, p.tx.gno)
		}
		if p.pos.Name != "" {
			safe, found = p.pos, true
		}
		i++
	}
	if i > 0 {
		q.points = append(q.points[:0], q.points[i:]...)
	}
	return safe, found
}

// reset forgets the rows in flight: a new reader starts a new sequence of them.
func (q *ackQueue) reset() {
	q.base, q.acked, q.points = 0, nil, nil
}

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
	"errors"
	"testing"

	"github.com/go-mysql-org/go-mysql/mysql"
	"github.com/go-mysql-org/go-mysql/replication"
	"github.com/google/uuid"
	"github.com/gsoultan/hermod"
)

const (
	srvA = "3e11fa47-71ca-11e1-9e33-c80aa9429562"
	srvB = "7b2c6a10-05ed-11f2-83df-ea1df0307f8e"
)

func gtids(t *testing.T, s string) *mysql.MysqlGTIDSet {
	t.Helper()
	set, err := parseGTIDs(s)
	if err != nil {
		t.Fatalf("parse %q: %v", s, err)
	}
	return set
}

func TestPlanGTID(t *testing.T) {
	for _, tc := range []struct {
		name                       string
		saved, executed, purged    string
		owned, accepted            string
		wantStart, wantLost, wantK string // wantK is the gap's key; empty for none
	}{
		{name: "the replica has everything", saved: srvA + ":1-10", executed: srvA + ":1-12," + srvB + ":1-3",
			wantStart: srvA + ":1-10"},
		{name: "the replica's purged history was all read", saved: srvA + ":1-10", executed: srvA + ":1-12", purged: srvA + ":1-8",
			wantStart: srvA + ":1-10"},
		// Asynchronous replication: the old primary's last writes never reached
		// the new one. They are forgotten, so that if they come later (the
		// replica was only behind) they are read again rather than skipped.
		{name: "the replica lost the tail", saved: srvA + ":1-10", executed: srvA + ":1-7," + srvB + ":1",
			wantStart: srvA + ":1-7", wantLost: srvA + ":8-10"},
		{name: "the new server purged changes not read", saved: srvA + ":1-10", executed: srvA + ":1-30", purged: srvA + ":1-20",
			wantK: "gtid:" + srvA + ":11-20"},
		{name: "that purge accepted", saved: srvA + ":1-10", executed: srvA + ":1-30", purged: srvA + ":1-20",
			accepted: "gtid:" + srvA + ":11-20", wantStart: srvA + ":1-20"},
		{name: "an older acceptance does not cover a later purge", saved: srvA + ":1-10", executed: srvA + ":1-30", purged: srvA + ":1-25",
			accepted: "gtid:" + srvA + ":11-20", wantK: "gtid:" + srvA + ":11-25"},
		// Following it would replay that server's whole history as changes.
		{name: "a server that shares no history", saved: srvA + ":1-10", executed: srvB + ":1-500",
			wantK: "server:" + srvB},
		{name: "a new history accepted", saved: srvA + ":1-10", executed: srvB + ":1-500", accepted: "server:" + srvB,
			wantStart: srvB + ":1-500"},
		// Restored from a backup or reset: this server hands its numbers out
		// again, and a set that holds them would skip the new changes.
		{name: "the server's own history went back", saved: srvA + ":1-4," + srvB + ":1-10", executed: srvA + ":1-4," + srvB + ":1-7",
			wantK: "rewound:" + srvA + ":1-4," + srvB + ":1-10"},
		{name: "going back accepted", saved: srvB + ":1-10", executed: srvB + ":1-7", accepted: "rewound:" + srvB + ":1-10",
			wantStart: srvB + ":1-7"},
		{name: "reset to nothing", saved: srvB + ":1-10", executed: "", wantK: "rewound:" + srvB + ":1-10"},
		// A transaction is sent to readers before the server counts it as
		// executed; meanwhile it is owned by the session committing it.
		{name: "still committing", saved: srvB + ":1-10", executed: srvB + ":1-9", owned: srvB + ":10",
			wantStart: srvB + ":1-10"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := gtidServer{uuid: srvB, executed: gtids(t, tc.executed), owned: gtids(t, tc.owned), purged: gtids(t, tc.purged)}
			saved := gtids(t, tc.saved)
			plan := planGTID(saved, srv, tc.accepted)
			if saved.String() != tc.saved {
				t.Errorf("planning changed the saved set to %s", saved)
			}
			if plan.gap != gapNone {
				if plan.key != tc.wantK {
					t.Errorf("gap key %q, want %q", plan.key, tc.wantK)
				}
				return
			}
			if tc.wantK != "" {
				t.Fatalf("no gap, want %q; start %s", tc.wantK, plan.start)
			}
			if plan.start.String() != tc.wantStart || plan.lost.String() != tc.wantLost {
				t.Errorf("start %q lost %q, want %q and %q", plan.start, plan.lost, tc.wantStart, tc.wantLost)
			}
		})
	}
}

func TestParseOwnedGTIDs(t *testing.T) {
	for raw, want := range map[string]string{
		"":                                "",
		srvA + ":5#12":                    srvA + ":5",
		srvA + ":5#12:7#3":                srvA + ":5:7",
		srvA + ":5#12,\n" + srvB + ":9#1": srvA + ":5," + srvB + ":9",
	} {
		set, err := parseOwnedGTIDs(raw)
		if err != nil || set.String() != want {
			t.Errorf("owned %q = %v, %v, want %q", raw, set, err, want)
		}
	}
}

func TestGTIDGapIsAGap(t *testing.T) {
	g := gtidGap(gtidPlan{gap: gapPurged, key: "gtid:x:1"}, mysql.Position{Name: "binlog.000002", Pos: 9}, srvA, srvB, "binlog.000005")
	if !errors.Is(g, hermod.ErrChangesMissing) || g.Key() != "gtid:x:1" || g.OldestKept != "binlog.000005:4" {
		t.Errorf("gap = %+v", g)
	}
}

// gtidReader drives the event handler the way canal does.
type gtidReader struct {
	t *testing.T
	m *MySQLSource
	h *mysqlEventHandler
}

func newGTIDReader(t *testing.T) gtidReader {
	m := NewMySQLSource("root@tcp(127.0.0.1:1)/x", true)
	m.acks.executed = gtids(t, srvA+":1-4")
	return gtidReader{t, m, &mysqlEventHandler{source: m}}
}

func (r gtidReader) begin(gno int64) {
	sid := uuid.MustParse(srvA)
	_ = r.h.OnGTID(&replication.EventHeader{EventType: replication.GTID_EVENT}, &replication.GTIDEvent{SID: sid[:], GNO: gno})
	_ = r.h.OnPosSynced(&replication.EventHeader{EventType: replication.QUERY_EVENT}, mysql.Position{Name: "b.000001", Pos: uint32(gno*100 + 1)}, nil, false)
}

func (r gtidReader) row() uint64 { return r.m.acks.emit() }

func (r gtidReader) query(pos uint32, force bool) {
	_ = r.h.OnPosSynced(&replication.EventHeader{EventType: replication.QUERY_EVENT}, mysql.Position{Name: "b.000001", Pos: pos}, nil, force)
}

func (r gtidReader) commit(pos uint32) {
	_ = r.h.OnPosSynced(&replication.EventHeader{EventType: replication.XID_EVENT}, mysql.Position{Name: "b.000001", Pos: pos}, nil, false)
}

func (r gtidReader) want(s string) {
	r.t.Helper()
	if got := r.m.GetState()[gtidSetKey]; got != s {
		r.t.Errorf("saved GTIDs %q, want %q", got, s)
	}
}

// A transaction counts as read only when it is over and every row of it is
// acknowledged. Anything recorded sooner is never sent again.
func TestAGTIDIsSavedOnceItsRowsAreAcknowledged(t *testing.T) {
	r := newGTIDReader(t)
	r.begin(5)
	a, b := r.row(), r.row()
	r.commit(590)
	r.begin(6)
	c := r.row()
	r.commit(690)
	r.want(srvA + ":1-4")
	r.m.acks.ack(c)
	r.m.acks.ack(a)
	r.want(srvA + ":1-4")
	r.m.acks.ack(b)
	r.want(srvA + ":1-6")
}

// A SAVEPOINT is a synced query inside the transaction: the rows after it
// are still to come.
func TestASavepointDoesNotFinishATransaction(t *testing.T) {
	r := newGTIDReader(t)
	r.begin(5)
	a := r.row()
	r.query(520, false)
	r.m.acks.ack(a)
	r.want(srvA + ":1-4")
	b := r.row()
	r.commit(590)
	r.want(srvA + ":1-4")
	r.m.acks.ack(b)
	r.want(srvA + ":1-5")
}

// A statement canal cannot parse (CREATE TRIGGER) is never reported as
// synced. Its GTID must not stay a hole in the set for good: once purged,
// the hole would look like a missed change.
func TestAStatementCanalSkipsIsCountedWhenTheNextBegins(t *testing.T) {
	r := newGTIDReader(t)
	_ = r.h.OnGTID(nil, &replication.GTIDEvent{SID: make([]byte, 16), GNO: 0}) // anonymous
	r.begin(5)
	r.want(srvA + ":1-4")
	r.begin(6)
	r.want(srvA + ":1-5")
}

// Closing canal reports a position with no event behind it, possibly in the
// middle of a transaction.
func TestClosingDoesNotFinishATransaction(t *testing.T) {
	r := newGTIDReader(t)
	r.begin(5)
	r.m.acks.ack(r.row())
	_ = r.h.OnPosSynced(nil, mysql.Position{Name: "b.000001", Pos: 501}, nil, true)
	r.want(srvA + ":1-4")
}

// A flow from before GTIDs were kept knows its set only once it has read up
// to the point where the server's own set was taken.
func TestAnOlderStateLearnsItsGTIDsOnceCaughtUp(t *testing.T) {
	r := newGTIDReader(t)
	r.m.ackedPos = mysql.Position{Name: "b.000001", Pos: 400}
	r.m.gtidFrom = mysql.Position{Name: "b.000001", Pos: 590}
	r.begin(5)
	r.commit(589)
	r.want("")
	r.begin(6)
	r.commit(690)
	r.want(srvA + ":1-6")
}

func TestTheGTIDSetSurvivesARestart(t *testing.T) {
	m := NewMySQLSource("x", true)
	m.SetState(map[string]string{"binlog_file": "b.000001", "binlog_pos": "7", "server": srvA, gtidSetKey: srvA + ":1-9"})
	if got := m.GetState()[gtidSetKey]; got != srvA+":1-9" {
		t.Errorf("state after a restart holds %q", got)
	}
	// Unreadable is unknown, never an empty set: that would replay everything.
	m = NewMySQLSource("x", true)
	m.SetState(map[string]string{"binlog_file": "b.000001", "binlog_pos": "7", gtidSetKey: "nonsense"})
	if got, ok := m.GetState()[gtidSetKey]; ok {
		t.Errorf("an unreadable set became %q", got)
	}
}

// MySQL 8.3's tagged GTIDs do not parse. Reading such a server by file and
// offset is right; taking part of its set for all of it is not.
func TestTaggedGTIDsAreNotFollowed(t *testing.T) {
	var s gtidServer
	if s.parse("", srvA+":1-5:backup:1-3", "") {
		t.Errorf("a tagged set was read as %s", s.executed)
	}
	if !s.parse("", srvA+":1-5,\n"+srvB+":1", srvA+":1-2") {
		t.Error("an ordinary set was refused")
	}
}

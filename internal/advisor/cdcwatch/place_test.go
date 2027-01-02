// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package cdcwatch

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/comm/source/mongodb"
)

// timestamp writes a time as a MongoDB source's state does.
func timestamp(at time.Time) string { return fmt.Sprintf("%d.1", at.Unix()) }

func oplog(reach time.Duration, size int64, minKeep time.Duration) mongodb.Oplog {
	return mongodb.Oplog{Oldest: now.Add(-reach), Newest: now, SizeBytes: size, MaxBytes: 1000, MinKeep: minKeep}
}

func scnOf(t *testing.T, s string) uint64 {
	t.Helper()
	n, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func placed(name string, active bool, state map[string]string) Input {
	return Input{Now: now, Owners: Owners{Places: []SourcePlace{{Name: name, State: state,
		Owners: []Owner{{SourceID: "s", SourceName: name, WorkflowID: "w", WorkflowName: "Sync orders", Active: active}}}}}}
}

func wantPlace(t *testing.T, h Holder, state State, status Status, alert bool) {
	t.Helper()
	if h.Kind != KindFlowPlace || h.State != state || h.Status != status || h.Alert != alert || !h.Hermod {
		t.Fatalf("got kind %s state %s status %s alert %v, want %s %s %v\n%s", h.Kind, h.State, h.Status, h.Alert, state, status, alert, h.Reason)
	}
}

// MySQL deletes a binlog file some time after it was finished, so the time a
// stopped flow has left is known exactly.
func TestMySQLPlaceCountsDownToTheFilesDeletion(t *testing.T) {
	const day = 24 * time.Hour
	for _, tc := range []struct {
		name     string
		file     string
		finished time.Duration // ago
		state    State
		status   Status
		alert    bool
		left     time.Duration
	}{
		{"in the file being written", "binlog.000014", 0, StateIdle, StatusOK, false, -1},
		{"finished two days ago", "binlog.000012", 2 * day, StateIdle, StatusOK, false, 5 * day},
		{"over half the time gone", "binlog.000012", 5 * day, StateAtRisk, StatusWarn, true, 2 * day},
		{"nearly deleted", "binlog.000012", 6*day + 12*time.Hour, StateAtRisk, StatusErr, true, 12 * time.Hour},
		{"due for deletion", "binlog.000012", 8 * day, StateAtRisk, StatusErr, true, 0},
		{"deleted", "binlog.000009", 0, StateLost, StatusErr, false, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := mySnapshot{LogBin: true, ExpireSeconds: 7 * 86400, Files: []string{"binlog.000012", "binlog.000013", "binlog.000014"},
				Finished: map[string]time.Time{"binlog.000012": now.Add(-tc.finished)}}
			h := holderNamed(t, assessMySQL(s, placed("orders-db", false, map[string]string{"binlog_file": tc.file, "binlog_pos": "4"})), "orders-db")
			wantPlace(t, h, tc.state, tc.status, tc.alert)
			want := tc.left.Seconds()
			if tc.left < 0 {
				want = -1
			}
			if h.LeftSeconds != want {
				t.Errorf("left %v s, want %v", h.LeftSeconds, want)
			}
		})
	}
}

// The file numbers of another server say nothing about this one; the flow
// itself reports that failover when it starts.
func TestMySQLPlaceOnAnotherServerIsNotJudged(t *testing.T) {
	s := mySnapshot{LogBin: true, ExpireSeconds: 86400, Files: []string{"binlog.000012"}, Server: "b"}
	r := assessMySQL(s, placed("orders-db", false, map[string]string{"binlog_file": "binlog.000001", "server": "a"}))
	for _, h := range r.Holders {
		if h.Kind == KindFlowPlace {
			t.Fatalf("judged a place on another server: %+v", h)
		}
	}
}

// Binlog that is never deleted cannot take a place away.
func TestMySQLPlaceIsSafeWhenBinlogIsKeptForever(t *testing.T) {
	s := mySnapshot{LogBin: true, Files: []string{"binlog.000001", "binlog.000002"}, Finished: map[string]time.Time{"binlog.000001": now.Add(-9000 * time.Hour)}}
	h := holderNamed(t, assessMySQL(s, placed("orders-db", false, map[string]string{"binlog_file": "binlog.000001"})), "orders-db")
	wantPlace(t, h, StateIdle, StatusOK, false)
}

// mongoState is a state whose place is ago before now.
func mongoState(ago time.Duration) map[string]string {
	return map[string]string{"stream_start_time": timestamp(now.Add(-ago))}
}

// The oplog drops its oldest changes to make room, so how long a place has
// depends on how fast the server is written to.
func TestMongoPlaceIsJudgedByTheOplogsReach(t *testing.T) {
	full := mongoSnapshot{Oplog: oplog(10*time.Hour, 1000, 0)}
	for _, tc := range []struct {
		name   string
		s      mongoSnapshot
		ago    time.Duration
		active bool
		state  State
		status Status
		alert  bool
		left   time.Duration
	}{
		{"just read", full, 10 * time.Second, true, StateReading, StatusOK, false, -1},
		{"switched off a while", full, 2 * time.Hour, false, StateIdle, StatusOK, false, 8 * time.Hour},
		{"over half gone", full, 6 * time.Hour, false, StateAtRisk, StatusWarn, true, 4 * time.Hour},
		{"nearly gone, and running", full, 9 * time.Hour, true, StateAtRisk, StatusErr, true, time.Hour},
		{"gone", full, 11 * time.Hour, false, StateLost, StatusErr, false, -1},
		// A new oplog has dropped nothing yet and has room for ten times this.
		{"oplog not full yet", mongoSnapshot{Oplog: oplog(10*time.Hour, 100, 0)}, 9 * time.Hour, false, StateIdle, StatusOK, false, 91 * time.Hour},
		{"kept for a set time", mongoSnapshot{Oplog: oplog(10*time.Hour, 1000, 72*time.Hour)}, 9 * time.Hour, false, StateIdle, StatusOK, false, 63 * time.Hour},
		// Five minutes is a restart, however short the oplog.
		{"restarting on a tiny oplog", mongoSnapshot{Oplog: oplog(4*time.Minute, 1000, 0)}, 3 * time.Minute, true, StateReading, StatusOK, false, time.Minute},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := holderNamed(t, assessMongo(tc.s, placed("shop", tc.active, mongoState(tc.ago))), "shop")
			wantPlace(t, h, tc.state, tc.status, tc.alert)
			want := tc.left.Seconds()
			if tc.left < 0 {
				return
			}
			if d := h.LeftSeconds - want; d > 2 || d < -2 {
				t.Errorf("left %v s, want %v", h.LeftSeconds, want)
			}
		})
	}
}

// A login that may not read the oplog gets the grant to add, not a guess.
func TestMongoWithoutOplogAccessSaysSo(t *testing.T) {
	r := assessMongo(mongoSnapshot{Limited: "no access"}, placed("shop", false, mongoState(9*time.Hour)))
	if r.Limited == "" || len(r.Alerts()) != 0 {
		t.Fatalf("got %+v", r)
	}
}

// Nothing in Oracle says when a backup job deletes redo, so there is no time
// to give, only how much of what is kept the flow is behind by.
func TestOraclePlaceIsJudgedByTheRedoKept(t *testing.T) {
	const hour = time.Hour
	for _, tc := range []struct {
		name   string
		scn    string
		at     time.Duration // ago; 0 for not known
		state  State
		status Status
		alert  bool
	}{
		{"keeping up", "990", 10 * time.Second, StateIdle, StatusOK, false},
		{"over half", "400", 6 * hour, StateAtRisk, StatusWarn, true},
		{"nearly all", "150", 9 * hour, StateAtRisk, StatusErr, true},
		{"too long ago for Oracle to date", "150", 0, StateAtRisk, StatusErr, true},
		{"gone", "50", 11 * hour, StateLost, StatusErr, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := oraSnapshot{OldestSCN: 100, CurrentSCN: 1000, OldestAt: now.Add(-10 * hour), CurrentAt: now, Times: map[uint64]time.Time{}}
			if tc.at > 0 {
				s.Times[scnOf(t, tc.scn)] = now.Add(-tc.at)
			}
			h := holderNamed(t, assessOracle(s, placed("erp", false, map[string]string{"logminer_scn": tc.scn})), "erp")
			wantPlace(t, h, tc.state, tc.status, tc.alert)
			if h.LeftSeconds != -1 {
				t.Errorf("left %v s, want unknown", h.LeftSeconds)
			}
		})
	}
}

// What a person is told has to fit what the flow is doing.
func TestPlaceSaysWhatToDo(t *testing.T) {
	s := mongoSnapshot{Oplog: oplog(10*time.Hour, 1000, 0)}
	off := holderNamed(t, assessMongo(s, placed("shop", false, mongoState(6*time.Hour))), "shop")
	for _, want := range []string{`"Sync orders" is not running`, "6 hours ago", "4 hours", "Start it"} {
		if !strings.Contains(off.Reason, want) {
			t.Errorf("a stopped flow's reason lacks %q: %s", want, off.Reason)
		}
	}
	if !strings.Contains(off.Fix, "minRetentionHours") {
		t.Errorf("fix %q", off.Fix)
	}
	on := holderNamed(t, assessMongo(s, placed("shop", true, mongoState(6*time.Hour))), "shop")
	if !strings.Contains(on.Reason, `"Sync orders" is running but behind`) || strings.Contains(on.Reason, "Start it") {
		t.Errorf("a running flow's reason: %s", on.Reason)
	}
}

func TestPlaceHeadlines(t *testing.T) {
	h := Holder{Kind: KindFlowPlace, Name: "orders-db", State: StateAtRisk, LeftSeconds: 2 * 86400}
	for _, tc := range []struct {
		left  float64
		state State
		want  string
	}{
		{2 * 86400, StateAtRisk, "orders-db: changes not read yet start to be deleted in about 2 days"},
		{0, StateAtRisk, "orders-db: changes not read yet can be deleted at any moment"},
		{-1, StateAtRisk, "orders-db: changes not read yet may be deleted soon"},
		{-1, StateLost, "orders-db: changes were deleted before they were read"},
	} {
		h.LeftSeconds, h.State = tc.left, tc.state
		if got := Headline("orders-db / other", h); got != tc.want {
			t.Errorf("headline %q, want %q", got, tc.want)
		}
	}
}

// Only a source a flow reads, by its change log, has a place to lose.
func TestOwnersOfKeepsThePlacesFlowsReadFrom(t *testing.T) {
	state := map[string]string{"binlog_file": "binlog.000001"}
	mk := func(id, typ, conn string, cfg map[string]string) Located {
		driver := map[string]string{"mysql": "mysql", "mongodb": "mongodb", "oracle": "oracle"}[typ]
		return Located{Source: storage.Source{ID: id, Name: id, Type: typ, Config: cfg, State: state}, Driver: driver, ConnStr: conn}
	}
	const my, mg, or = "u:p@tcp(db:3306)/shop", "mongodb://u:p@m1:27017,m2:27017/shop?replicaSet=rs0", "oracle://u:p@db:1521/ERP"
	all := []Located{
		mk("my", "mysql", my, nil), mk("my-polls", "mysql", my, map[string]string{"use_cdc": "false"}), mk("my-unused", "mysql", my, nil),
		mk("mg", "mongodb", mg, nil),
		mk("or", "oracle", or, map[string]string{"cdc_method": "logminer"}), mk("or-polls", "oracle", or, nil),
	}
	var flows []storage.Workflow
	for _, l := range all {
		if l.Source.ID != "my-unused" {
			flows = append(flows, storage.Workflow{ID: "w-" + l.Source.ID, Nodes: []storage.WorkflowNode{{Type: "source", RefID: l.Source.ID}}})
		}
	}
	for driver, c := range map[string]struct{ conn, want string }{"mysql": {my, "my"}, "mongodb": {mg, "mg"}, "oracle": {or, "or"}} {
		got := OwnersOf(TargetOf(driver, c.conn), all, flows).Places
		if len(got) != 1 || got[0].Name != c.want {
			t.Errorf("%s places %+v, want only %s", driver, got, c.want)
		}
	}
}

// One oplog serves every database on a deployment, so one check covers them.
func TestTargetOfMongo(t *testing.T) {
	a := TargetOf("mongodb", "mongodb://u:p%40ss@m1:27017,m2:27017/shop?replicaSet=rs0")
	b := TargetOf("mongodb", "mongodb://m1:27017,m2:27017/crm")
	if a.Key != b.Key || a.Key != "mongodb|m1:27017,m2:27017|" {
		t.Fatalf("keys %q and %q", a.Key, b.Key)
	}
}

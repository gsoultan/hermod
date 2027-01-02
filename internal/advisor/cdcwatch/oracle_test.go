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
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/sijms/go-ora/v2/network"
)

const gib = int64(1) << 30

func oraHealthy() oraSnapshot {
	return oraSnapshot{
		LogMode:       "ARCHIVELOG",
		Area:          &oraArea{Name: "/u01/fra", LimitBytes: 100 * gib, UsedBytes: 40 * gib, Files: 12},
		Dests:         []oraDest{{ID: 1, Status: "VALID", Binding: "MANDATORY", Destination: recoveryDest}},
		ArchivedBytes: 30 * gib, ArchivedFiles: 9, LastDayBytes: 10 * gib,
	}
}

func oneHolder(t *testing.T, r Report) Holder {
	t.Helper()
	if len(r.Holders) != 1 {
		t.Fatalf("want one holder, got %+v", r.Holders)
	}
	return r.Holders[0]
}

func TestOracleRecoveryAreaStatusFollowsWhatOracleCannotClear(t *testing.T) {
	for _, tc := range []struct {
		name              string
		used, reclaimable int64
		status            Status
		alert             bool
		pct               string
	}{
		{"room left", 84, 0, StatusOK, false, "84% full"},
		{"Oracle's own warning level", 85, 0, StatusWarn, true, "85% full"},
		{"Oracle's own critical level", 97, 0, StatusErr, true, "97% full"},
		// Oracle deletes reclaimable files by itself when it needs the
		// room, so an area it can clear is not filling up.
		{"full of files Oracle can clear", 99, 50, StatusOK, false, "49% full"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := oraHealthy()
			s.Area.UsedBytes, s.Area.ReclaimableBytes = tc.used*gib, tc.reclaimable*gib
			h := oneHolder(t, assessOracle(s, Input{}))
			if h.Status != tc.status || h.Alert != tc.alert {
				t.Fatalf("status %s alert %v, want %s %v", h.Status, h.Alert, tc.status, tc.alert)
			}
			if !strings.Contains(h.Reason, tc.pct) {
				t.Fatalf("reason %q does not say %q", h.Reason, tc.pct)
			}
			if h.HeldBytes != (tc.used-tc.reclaimable)*gib || h.LimitBytes != 100*gib {
				t.Fatalf("held %d of %d", h.HeldBytes, h.LimitBytes)
			}
			if (h.Fix != "") != tc.alert {
				t.Fatalf("fix %q with alert %v", h.Fix, tc.alert)
			}
		})
	}
}

func TestOracleFillingAreaSaysWhenAndHow(t *testing.T) {
	s := oraHealthy()
	s.Area.UsedBytes, s.LastDayBytes = 90*gib, 40*gib
	h := oneHolder(t, assessOracle(s, Input{Owners: Owners{LogMiner: []Owner{{SourceName: "erp", WorkflowID: "w", WorkflowName: "Orders", Active: true}}}}))
	// 10 GB left at 40 GB a day is 6 hours.
	for _, want := range []string{"ORA-00257", "about 6 hours"} {
		if !strings.Contains(h.Reason, want) {
			t.Errorf("reason %q lacks %q", h.Reason, want)
		}
	}
	if h.Fix != "ALTER SYSTEM SET db_recovery_file_dest_size = 150G SCOPE = BOTH;" {
		t.Errorf("fix %q", h.Fix)
	}
	// Deleting archived redo is the other way out, and it is what makes a
	// LogMiner flow lose its place.
	if !strings.Contains(h.Caution, `"Orders"`) || !strings.Contains(h.Caution, "CDB$ROOT") {
		t.Errorf("caution %q", h.Caution)
	}
	if got := Headline("erp", h); got != "erp: the Oracle archive area is 90% full" {
		t.Errorf("headline %q", got)
	}
}

func TestOracleDestinationThatCannotBeWritten(t *testing.T) {
	failing := oraDest{ID: 1, Status: "ERROR", Binding: "MANDATORY", Destination: "/u01/arch", Error: "ORA-19504: failed to create file"}
	t.Run("the only one stops the database", func(t *testing.T) {
		s := oraHealthy()
		s.Area, s.Dests = nil, []oraDest{failing}
		h := oneHolder(t, assessOracle(s, Input{}))
		if h.State != StateFull || h.Status != StatusErr || !h.Alert || !strings.Contains(h.Reason, "ORA-19504") {
			t.Fatalf("%+v", h)
		}
		if got := Headline("erp", h); got != "erp: Oracle cannot write its archived redo" {
			t.Errorf("headline %q", got)
		}
	})
	t.Run("an optional copy does not", func(t *testing.T) {
		s := oraHealthy()
		failing.ID, failing.Binding = 2, "OPTIONAL"
		s.Dests = append(s.Dests, failing)
		r := assessOracle(s, Input{})
		if len(r.Holders) != 2 || r.Holders[0].Status != StatusWarn || len(r.Alerts()) != 0 {
			t.Fatalf("%+v", r.Holders)
		}
	})
	t.Run("the recovery area itself is one problem, not two", func(t *testing.T) {
		s := oraHealthy()
		s.Dests[0].Status, s.Dests[0].Error = "ERROR", "ORA-19809: limit exceeded for recovery files"
		h := oneHolder(t, assessOracle(s, Input{}))
		if h.State != StateFull || h.Status != StatusErr || !strings.Contains(h.Reason, "ORA-19809") || h.Fix == "" {
			t.Fatalf("%+v", h)
		}
	})
}

// Oracle does not report how full an ordinary disk is. Saying "fine" there
// would be a promise Hermod cannot keep.
func TestOraclePlainDirectoryAdmitsItCannotSeeTheDisk(t *testing.T) {
	s := oraHealthy()
	s.Area = nil
	s.Dests[0].Destination = "/u01/arch"
	h := oneHolder(t, assessOracle(s, Input{}))
	if h.Status != StatusOK || h.Alert || h.HeldBytes != 30*gib || !strings.Contains(h.Reason, "does not report how full") {
		t.Fatalf("%+v", h)
	}
}

func TestOracleWithoutArchiving(t *testing.T) {
	h := oneHolder(t, assessOracle(oraSnapshot{LogMode: "NOARCHIVELOG"}, Input{}))
	if h.State != StateOff || h.Status != StatusWarn || h.Alert || !strings.Contains(h.Fix, "ALTER DATABASE ARCHIVELOG") {
		t.Fatalf("%+v", h)
	}
}

func TestOracleThatHidesItsViewsIsNotReportedFine(t *testing.T) {
	r := assessOracle(oraSnapshot{Hidden: []string{viewLogMode, viewArea, viewDests, viewArchived}, ArchivedBytes: -1, LastDayBytes: -1}, Input{})
	if r.Limited == "" || len(r.Holders) != 0 {
		t.Fatalf("%+v", r)
	}
}

func TestOnlyLogMinerOracleSourcesAreWatched(t *testing.T) {
	src := func(cfg hermod.StringMap) storage.Source {
		return storage.Source{ID: "s", Name: "erp", Type: "oracle", Config: cfg}
	}
	if e, ok := watchable(src(hermod.StringMap{"cdc_method": "logminer"})); !ok || e != EngineOracle || pollsOnly(src(hermod.StringMap{"cdc_method": "logminer"})) {
		t.Fatalf("logminer: %v %v", e, ok)
	}
	for _, cfg := range []hermod.StringMap{{}, {"cdc_method": "incremental"}, {"cdc_method": "logminer", "use_cdc": "false"}} {
		if !pollsOnly(src(cfg)) {
			t.Errorf("%v does not read redo", cfg)
		}
	}
}

func TestOracleSourcesShareADatabaseAndOwnItsRedo(t *testing.T) {
	const conn = "oracle://hermod:pw@db:1521/ORCL"
	target := TargetOf("oracle", conn)
	if target.Key != "oracle|db:1521|orcl" || target.User != "hermod" {
		t.Fatalf("%+v", target)
	}
	if strings.Contains(target.Key, "pw") {
		t.Fatal("the key carries the password")
	}
	lm := Located{Driver: "oracle", ConnStr: conn, Source: storage.Source{ID: "a", Name: "erp", Type: "oracle", Config: hermod.StringMap{"cdc_method": "logminer"}}}
	poll := Located{Driver: "oracle", ConnStr: conn, Source: storage.Source{ID: "b", Name: "poll", Type: "oracle"}}
	got := OwnersOf(target, []Located{lm, poll}, nil).LogMiner
	if len(got) != 1 || got[0].SourceID != "a" {
		t.Fatalf("%+v", got)
	}
}

func TestPaceText(t *testing.T) {
	for _, tc := range []struct {
		left, perDay int64
		want         time.Duration
		ok           bool
	}{{10, 40, 6 * time.Hour, true}, {10, 0, 0, false}, {10, -1, 0, false}, {1000, 1, 0, false}, {0, 5, 0, false}} {
		if got, ok := timeToFill(tc.left*gib, tc.perDay*gib); got != tc.want || ok != tc.ok {
			t.Errorf("%+v: %v %v", tc, got, ok)
		}
	}
}

// A full archive area also refuses every new login but SYSDBA's. Hermod
// used to see only a database it could not reach, and raised nothing at the
// one moment the warning matters most.
func TestOracleThatRefusesLoginsBecauseItIsFull(t *testing.T) {
	refused := fmt.Errorf("connect: %w", &network.OracleError{ErrCode: 257, ErrMsg: "ORA-00257: Archiver error. Connect AS SYSDBA only until resolved."})
	if !archiverStuck(refused) {
		t.Fatal("ORA-00257 is the archive area being full")
	}
	if archiverStuck(&network.OracleError{ErrCode: 1017}) || archiverStuck(errors.New("connection refused")) {
		t.Fatal("any other refusal is not")
	}
	r := assessOracle(oraSnapshot{Stuck: true, ArchivedBytes: -1, LastDayBytes: -1}, Input{})
	h := oneHolder(t, r)
	if h.State != StateFull || h.Status != StatusErr || !h.Alert {
		t.Fatalf("%+v", h)
	}
}

// Going from 90% full to refusing logins must not read as the 90% being
// cleared.
func TestABlindReportClearsNothing(t *testing.T) {
	var sent []string
	w := NewWatcher(Deps{Alert: func(_ context.Context, level, title, _ string) { sent = append(sent, level+" "+title) }})
	e := Entry{Key: "k", Sources: []SourceRef{{Name: "erp"}}}
	send := func(r Report) {
		sent = nil
		e.Report = &r
		w.alertChanges(t.Context(), e)
	}
	filling := oraHealthy()
	filling.Area.UsedBytes = 90 * gib
	send(assessOracle(filling, Input{}))
	if !slices.Equal(sent, []string{"WARN erp: the Oracle archive area is 90% full"}) {
		t.Fatalf("%v", sent)
	}
	send(assessOracle(oraSnapshot{Stuck: true}, Input{}))
	if !slices.Equal(sent, []string{"ERROR erp: Oracle cannot write its archived redo"}) {
		t.Fatalf("%v", sent)
	}
	send(assessOracle(oraHealthy(), Input{}))
	if len(sent) != 2 || !strings.HasPrefix(sent[0], "INFO") || !strings.HasPrefix(sent[1], "INFO") {
		t.Fatalf("%v", sent)
	}
}

// A view the user may no longer read says nothing about whether the problem
// is gone. It used to send "no longer a problem" for an area still 90% full.
func TestAHiddenViewClearsOnlyWhatItCannotAnswerFor(t *testing.T) {
	var sent []string
	w := NewWatcher(Deps{Alert: func(_ context.Context, level, title, _ string) { sent = append(sent, level+" "+title) }})
	e := Entry{Key: "k", Sources: []SourceRef{{Name: "erp"}}}
	send := func(s oraSnapshot) []string {
		sent = nil
		r := assessOracle(s, Input{})
		e.Report = &r
		w.alertChanges(t.Context(), e)
		return sent
	}
	filling := oraHealthy()
	filling.Area.UsedBytes = 90 * gib
	send(filling)

	hidden := oraHealthy()
	hidden.Area, hidden.Hidden = nil, []string{viewArea}
	if got := send(hidden); len(got) != 0 {
		t.Fatalf("the area could not be read, yet %v", got)
	}
	// The destinations say nothing about how full the area is, so their
	// grant missing must not keep the alert alive for ever.
	room := oraHealthy()
	room.Dests, room.Hidden = nil, []string{viewDests}
	if got := send(room); len(got) != 1 || !strings.HasPrefix(got[0], "INFO") {
		t.Fatalf("%v", got)
	}
}

// Without the grant on the area it used to be called an ordinary directory
// that works without trouble.
func TestOracleAreaItMayNotReadIsNotAPlainDirectory(t *testing.T) {
	s := oraHealthy()
	s.Area, s.Hidden = nil, []string{viewArea}
	r := assessOracle(s, Input{})
	if len(r.Holders) != 0 || !strings.Contains(r.Limited, viewArea) {
		t.Fatalf("%+v", r)
	}
	s.Dests[0].Status = "ERROR"
	if h := oneHolder(t, assessOracle(s, Input{})); h.State != StateFull || !h.Alert {
		t.Fatalf("a failing area is still known: %+v", h)
	}
}

func TestOracleDestinationWithABadParameterIsNotSilent(t *testing.T) {
	s := oraHealthy()
	s.Area, s.Dests = nil, []oraDest{{ID: 1, Status: "BAD PARAM", Binding: "MANDATORY", Destination: "/nope"}}
	if h := oneHolder(t, assessOracle(s, Input{})); h.State != StateFull || !h.Alert {
		t.Fatalf("%+v", h)
	}
}

// The database goes on while another destination works, so an optional
// recovery area is not worth waking someone for.
func TestOracleOptionalAreaBesideAWorkingDestination(t *testing.T) {
	for name, used := range map[string]int64{"failing": 40, "nearly full": 98} {
		t.Run(name, func(t *testing.T) {
			s := oraHealthy()
			s.Area.UsedBytes = used * gib
			s.Dests[0].Binding = "OPTIONAL"
			s.Dests = append(s.Dests, oraDest{ID: 2, Status: "VALID", Binding: "OPTIONAL", Destination: "/u02/arch"})
			if name == "failing" {
				s.Dests[0].Status = "ERROR"
			}
			h := oneHolder(t, assessOracle(s, Input{}))
			if h.Status != StatusWarn || h.Alert || strings.Contains(h.Reason, "ORA-00257") || !strings.Contains(h.Reason, "Another destination still works") {
				t.Fatalf("%+v", h)
			}
		})
	}
}

// An area with room that cannot be written is not short of space, so a
// bigger quota would not help and no time to fill applies.
func TestOracleAreaThatFailsWithRoomLeft(t *testing.T) {
	s := oraHealthy()
	s.Dests[0].Status, s.Dests[0].Error = "ERROR", "ORA-19504: failed to create file"
	h := oneHolder(t, assessOracle(s, Input{}))
	if !h.Alert || h.Fix != "" || strings.Contains(h.Reason, "last day's pace") || !strings.Contains(h.Caution, "disk") {
		t.Fatalf("%+v", h)
	}
}

// Each used to show the total of both, so the report counted it twice.
func TestOraclePlainDestinationsShowTheirOwnRedo(t *testing.T) {
	s := oraHealthy()
	s.Area = nil
	s.Dests = []oraDest{{ID: 1, Status: "VALID", Destination: "/a"}, {ID: 2, Status: "VALID", Destination: "/b"}}
	s.ByDest = map[int]oraArchived{1: {Bytes: 10 * gib}, 2: {Bytes: 20 * gib}}
	if r := assessOracle(s, Input{}); r.HeldBytes != 30*gib {
		t.Fatalf("held %d", r.HeldBytes/gib)
	}
}

// RMAN writes its backups to the recovery area unless told otherwise, so
// the plain command can fill the very place that is full.
func TestOracleFreeingSpaceBacksUpSomewhereElse(t *testing.T) {
	if c := freeingCaution(Input{}); !strings.Contains(c, "BACKUP FORMAT '/another/disk/%U' ARCHIVELOG ALL DELETE INPUT") || !strings.Contains(c, "outside the recovery area") {
		t.Fatal(c)
	}
}

// Only a missing grant is answered with a GRANT. A dropped connection is an
// error, and clears nothing.
func TestOracleMissingGrant(t *testing.T) {
	for code, want := range map[int]bool{942: true, 1031: true, 904: false, 3113: false} {
		if got := notGranted(fmt.Errorf("x: %w", &network.OracleError{ErrCode: code})); got != want {
			t.Errorf("ORA-%05d: %v", code, got)
		}
	}
	if notGranted(errors.New("EOF")) {
		t.Error("a dropped connection is not a missing grant")
	}
}

// Both can go wrong at once, and freeing a full area is what deletes the redo
// a stopped flow still needs. Each keeps its own row and its own alert.
func TestOracleReportsAFillingAreaAndAPlaceAtRiskTogether(t *testing.T) {
	s := oraHealthy()
	s.Area.UsedBytes = 90 * gib
	s.OldestSCN, s.CurrentSCN, s.OldestAt, s.CurrentAt = 100, 1000, now.Add(-10*time.Hour), now
	s.Times = map[uint64]time.Time{400: now.Add(-6 * time.Hour)}
	r := assessOracle(s, placed("erp", false, map[string]string{"logminer_scn": "400"}))
	if len(r.Holders) != 3 || len(r.Alerts()) != 2 {
		t.Fatalf("holders %+v", r.Holders)
	}
	if h := holderNamed(t, r, areaName); h.State != StateFilling {
		t.Errorf("area %+v", h)
	}
	if h := holderNamed(t, r, "erp"); h.State != StateAtRisk {
		t.Errorf("place %+v", h)
	}
}

// Losing the grant says nothing about the flow's place, so the warning about
// it stays. The area is still judged by the grants it has.
func TestOracleHiddenRedoReachClearsNoPlace(t *testing.T) {
	s := oraHealthy()
	s.ReachHidden = true
	r := assessOracle(s, placed("erp", false, map[string]string{"logminer_scn": "400"}))
	if r.judged("erp") || !r.judged(areaName) {
		t.Fatalf("unseen %v", r.Unseen)
	}
	if !strings.Contains(r.Limited, "V_$LOG") || len(r.Holders) != 1 {
		t.Fatalf("%+v", r)
	}
}

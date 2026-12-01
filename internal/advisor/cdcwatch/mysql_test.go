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

import "testing"

func TestMySQLBinlogNeverDeleted(t *testing.T) {
	s := mySnapshot{LogBin: true, ExpireSeconds: 0, BinlogBytes: 40 * gb, BinlogFiles: 300}
	h := holderNamed(t, assessMySQL(s, Input{}), "Binlog retention")
	if h.Status != StatusWarn || !h.Alert || h.Fix == "" {
		t.Fatalf("got %s alert %v fix %q", h.Status, h.Alert, h.Fix)
	}
	s.BinlogBytes = gb
	if h := holderNamed(t, assessMySQL(s, Input{}), "Binlog retention"); h.Alert {
		t.Error("a small binlog that is never deleted is worth a look, not an alert")
	}
}

func TestMySQLBinlogKeptForAWeek(t *testing.T) {
	s := mySnapshot{LogBin: true, ExpireSeconds: 7 * 86400, BinlogBytes: 12 * gb}
	h := holderNamed(t, assessMySQL(s, Input{}), "Binlog retention")
	if h.Status != StatusOK || h.Alert {
		t.Fatalf("got %s alert %v", h.Status, h.Alert)
	}
}

func TestMySQLReaders(t *testing.T) {
	s := mySnapshot{LogBin: true, ExpireSeconds: 86400, Readers: []myReader{
		{ID: 1, User: "hermod", Host: "10.0.0.5:51234", Seconds: 60, Command: "Binlog Dump"},
		{ID: 2, User: "maxwell", Host: "10.0.4.17:40000", Seconds: 34 * 86400, Command: "Binlog Dump GTID"},
	}}
	owners := Owners{Users: map[string][]Owner{"hermod": {{SourceID: "s", WorkflowID: "w", WorkflowName: "Shop"}}}}
	r := assessMySQL(s, Input{Owners: owners})
	if h := holderNamed(t, r, "Binlog reader 10.0.0.5"); !h.Hermod || h.State != StateReading {
		t.Errorf("hermod reader: %+v", h)
	}
	other := holderNamed(t, r, "Binlog reader 10.0.4.17")
	if other.Hermod || other.State != StateOther || other.Alert {
		t.Errorf("other reader: %+v", other)
	}
}

func TestMySQLExpireSecondsReadsEitherVariable(t *testing.T) {
	for _, tc := range []struct {
		vars map[string]string
		want int64
	}{
		{map[string]string{"binlog_expire_logs_seconds": "2592000", "expire_logs_days": "0"}, 2592000},
		{map[string]string{"binlog_expire_logs_seconds": "0", "expire_logs_days": "3"}, 3 * 86400},
		{map[string]string{"expire_logs_days": "0.5"}, 43200},
		{map[string]string{"binlog_expire_logs_seconds": "0", "expire_logs_days": "0"}, 0},
	} {
		if got := expireSeconds(tc.vars); got != tc.want {
			t.Errorf("expireSeconds(%v) = %d, want %d", tc.vars, got, tc.want)
		}
	}
}

func TestMySQLBinlogOff(t *testing.T) {
	r := assessMySQL(mySnapshot{}, Input{})
	if len(r.Holders) != 0 || len(r.Notes) == 0 {
		t.Fatalf("got %+v", r)
	}
}

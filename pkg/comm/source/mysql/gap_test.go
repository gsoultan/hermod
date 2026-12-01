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

// A resumed reader whose binlog the server purged used to be handed the
// oldest file still kept without a word, so every change in the purged files
// was skipped. It must stop and say so until a person accepts the gap.
func TestBinlogResume(t *testing.T) {
	last := mysql.Position{Name: "binlog.000009", Pos: 1200}
	for _, tc := range []struct {
		name, oldest, accepted string
		want                   mysql.Position
		missing                bool
	}{
		{"its file is still kept", "binlog.000009", "", last, false},
		{"an older file was purged", "binlog.000003", "", last, false},
		{"it was purged", "binlog.000010", "", mysql.Position{}, true},
		{"file numbers are compared as numbers", "binlog.000010", "", mysql.Position{}, true},
		{"a person accepted this gap", "binlog.000010", "binlog.000010:4", mysql.Position{Name: "binlog.000010", Pos: 4}, false},
		{"a person accepted an earlier gap", "binlog.000012", "binlog.000010:4", mysql.Position{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, missing := binlogResume(last, tc.oldest, tc.accepted)
			if missing != tc.missing || got != tc.want {
				t.Errorf("binlogResume(%v, %q, %q) = %v, %v; want %v, %v", last, tc.oldest, tc.accepted, got, missing, tc.want, tc.missing)
			}
		})
	}
}

func TestBinlogOlderComparesTheSequenceNumber(t *testing.T) {
	if !binlogOlder("mysql-bin.999999", "mysql-bin.1000000") {
		t.Error("mysql-bin.999999 should be older than mysql-bin.1000000")
	}
	if binlogOlder("binlog.000010", "binlog.000009") {
		t.Error("binlog.000010 is not older than binlog.000009")
	}
}

func TestBinlogGapNamesBothPositions(t *testing.T) {
	g := binlogGap(mysql.Position{Name: "binlog.000009", Pos: 1200}, "binlog.000010")
	if g.Engine != "mysql" || g.LastRead != "binlog.000009:1200" || g.OldestKept != "binlog.000010:4" {
		t.Errorf("gap = %+v", g)
	}
}

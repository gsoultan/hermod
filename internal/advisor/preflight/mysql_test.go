// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package preflight

import (
	"strings"
	"testing"
)

func myReady() myFacts {
	return myFacts{
		LogBin: true, Format: "ROW", RowImage: "FULL", ExpireSeconds: 7 * 86400,
		GTIDMode: "ON",
		Account:  "'hermod'@'%'",
		Grants:   []string{"GRANT SELECT, REPLICATION SLAVE, REPLICATION CLIENT ON *.* TO `hermod`@`%`"},
	}
}

func TestAReadyMySQLServerPasses(t *testing.T) {
	if r := assessMySQL(myReady()); r.Blocking() {
		t.Errorf("a ready server blocks: %+v", r.Checks)
	}
	f := myReady()
	f.Grants = []string{"GRANT ALL PRIVILEGES ON *.* TO `root`@`%` WITH GRANT OPTION"}
	if r := assessMySQL(f); r.Blocking() {
		t.Errorf("ALL PRIVILEGES blocks: %+v", r.Checks)
	}
	// MariaDB 10.5 split REPLICATION CLIENT into BINLOG MONITOR.
	f.Grants = []string{"GRANT REPLICATION SLAVE, BINLOG MONITOR ON *.* TO `hermod`@`%`"}
	if r := assessMySQL(f); r.Blocking() {
		t.Errorf("MariaDB's BINLOG MONITOR blocks: %+v", r.Checks)
	}
}

func TestAMySQLServerNotSetUpForCDC(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status Status
		title  string
		fix    string
		change func(*myFacts)
	}{
		{"no binlog", Err, "The binary log is off", "log_bin", func(f *myFacts) { f.LogBin = false }},
		{"statement format", Err, "binlog_format is STATEMENT", "binlog_format = 'ROW'", func(f *myFacts) { f.Format = "STATEMENT" }},
		// M4: an update would carry only the columns it changed.
		{"minimal image", Warn, "binlog_row_image is MINIMAL", "binlog_row_image = 'FULL'", func(f *myFacts) { f.RowImage = "MINIMAL" }},
		{"no replication grant", Err, "cannot read the binary log", "GRANT REPLICATION SLAVE, REPLICATION CLIENT ON *.* TO 'hermod'@'%';", func(f *myFacts) {
			f.Grants = []string{"GRANT SELECT ON `shop`.* TO `hermod`@`%`"}
		}},
		// M5: without GTIDs a failover stops the flow.
		{"no GTIDs", Warn, "gtid_mode is OFF", "SET GLOBAL gtid_mode = ON;", func(f *myFacts) { f.GTIDMode = "OFF" }},
		{"short retention", Warn, "Binary logs are kept for 6 hours", "binlog_expire_logs_seconds", func(f *myFacts) { f.ExpireSeconds = 6 * 3600 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := myReady()
			tc.change(&f)
			c := find(t, assessMySQL(f), tc.title)
			if c.Status != tc.status || !strings.Contains(c.Fix, tc.fix) {
				t.Errorf("check = %+v", c)
			}
		})
	}
}

// MariaDB has no gtid_mode: there is nothing to turn on, so nothing is said.
func TestAServerWithoutGTIDModeIsNotAskedForIt(t *testing.T) {
	f := myReady()
	f.GTIDMode = ""
	for _, c := range assessMySQL(f).Checks {
		if strings.Contains(c.Title, "gtid_mode") {
			t.Errorf("check = %+v", c)
		}
	}
}

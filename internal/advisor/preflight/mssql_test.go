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

func msReady() msFacts {
	return msFacts{
		DatabaseCDC: true, Agent: "Running",
		Tables: []msTable{{Schema: "dbo", Name: "orders", Exists: true, Tracked: true}},
	}
}

func TestAReadySQLServerPasses(t *testing.T) {
	if r := assessSQLServer(msReady()); r.Blocking() {
		t.Errorf("a ready server blocks: %+v", r.Checks)
	}
	// Azure SQL Database runs the capture without an Agent.
	f := msReady()
	f.Agent = ""
	f.NoAgent = true
	if r := assessSQLServer(f); r.Blocking() {
		t.Errorf("Azure SQL Database blocks: %+v", r.Checks)
	}
}

func TestASQLServerNotSetUpForCDC(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status Status
		title  string
		fix    string
		change func(*msFacts)
	}{
		{"database", Err, "Change capture is off for this database", "sys.sp_cdc_enable_db", func(f *msFacts) { f.DatabaseCDC = false; f.Tables[0].Tracked = false }},
		{"agent stopped", Err, "SQL Server Agent is Stopped", "Start the SQL Server Agent", func(f *msFacts) { f.Agent = "Stopped" }},
		{"agent unknown", Warn, "Could not tell whether SQL Server Agent is running", "", func(f *msFacts) { f.Agent = "" }},
		{"table", Err, "dbo.orders is not captured", "@source_schema = N'dbo', @source_name = N'orders'", func(f *msFacts) { f.Tables[0].Tracked = false }},
		// S4: the capture instance keeps the column list it was made with.
		{"new columns", Warn, "dbo.orders has columns change capture does not see", "second capture instance", func(f *msFacts) { f.Tables[0].Uncaptured = []string{"discount"} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := msReady()
			tc.change(&f)
			c := find(t, assessSQLServer(f), tc.title)
			if c.Status != tc.status || !strings.Contains(c.Fix+c.Detail, tc.fix) {
				t.Errorf("check = %+v", c)
			}
		})
	}
}

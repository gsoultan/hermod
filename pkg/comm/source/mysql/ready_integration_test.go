// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

//go:build integration

package mysql

import "testing"

// IsReady is what the source Test button runs for a MySQL source with change
// capture on. It scanned each SHOW VARIABLES row into (&err, &value): the
// first column, Variable_name, went into an error value, which database/sql
// refuses. So the Test failed for every MySQL CDC source, on a server that
// was configured correctly, with "unsupported Scan, storing driver.Value type
// []uint8 into type *error".
func TestIsReadyPassesOnARowBinlogServer(t *testing.T) {
	dsn, db, _ := requireMySQL(t)
	var format string
	if err := db.QueryRowContext(t.Context(), "SELECT @@GLOBAL.binlog_format").Scan(&format); err != nil {
		t.Fatalf("reading binlog_format: %v", err)
	}
	if format != "ROW" {
		t.Skipf("this server's binlog_format is %s; the test needs ROW", format)
	}

	if err := NewMySQLSource(dsn, true).IsReady(t.Context()); err != nil {
		t.Fatalf("IsReady on a ROW binlog server: %v", err)
	}
}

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

package mssqldriver_test

import (
	"database/sql"
	"os"
	"testing"
	"time"

	_ "github.com/gsoultan/hermod/pkg/infra/mssqldriver"
)

// A time.Time argument is stored as go-mssqldb stored it: the wall time at the
// value's own offset in every column type, and the offset itself in a
// datetimeoffset column. caduceus binds a plain time.Time as datetime2 in UTC,
// which put 20:04:05 in the datetime column and +00:00 in the datetimeoffset
// one for this value.
func TestTimeArgumentsAreStoredAsGoMSSQLDBStoredThem(t *testing.T) {
	dsn := os.Getenv("MSSQL_DSN")
	if os.Getenv("HERMOD_INTEGRATION") != "1" || dsn == "" {
		t.Skip("integration: set HERMOD_INTEGRATION=1 and MSSQL_DSN to run")
	}
	db, err := sql.Open("sqlserver", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	in := time.Date(2024, 1, 2, 3, 4, 5, 123000000, time.FixedZone("", 7*3600))
	var dt, dto, d string
	err = db.QueryRowContext(t.Context(), `
		DECLARE @t TABLE (dt datetime2(3), dto datetimeoffset(3), d date);
		INSERT INTO @t VALUES (@p1, @p1, @p1);
		SELECT CONVERT(nvarchar(40), dt, 121), CONVERT(nvarchar(40), dto, 121), CONVERT(nvarchar(10), d, 23) FROM @t;`,
		in).Scan(&dt, &dto, &d)
	if err != nil {
		t.Fatal(err)
	}
	if dt != "2024-01-02 03:04:05.123" || dto != "2024-01-02 03:04:05.123 +07:00" || d != "2024-01-02" {
		t.Errorf("stored datetime2 %q, datetimeoffset %q, date %q", dt, dto, d)
	}
}

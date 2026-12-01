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

// Two sources on one database must be checked once and reported as one
// database, whatever form their connection strings take. Credentials must
// never reach the key, which is shown and logged.
func TestTargetOf(t *testing.T) {
	for _, tc := range []struct {
		driver, conn, key, user string
	}{
		{"pgx", "postgres://hermod:secret@DB.internal:5432/orders?sslmode=disable", "postgres|db.internal:5432|orders", "hermod"},
		{"pgx", "postgres://other:pw@db.internal/orders", "postgres|db.internal:5432|orders", "other"},
		{"pgx", "host=db.internal port=5432 dbname=orders user=hermod password=secret", "postgres|db.internal:5432|orders", "hermod"},
		{"sqlserver", "sqlserver://sa:pw@sql1:1433?database=Sales", "sqlserver|sql1:1433|sales", "sa"},
		{"mysql", "hermod:secret@tcp(shop:3306)/shop?parseTime=true", "mysql|shop:3306|shop", "hermod"},
		{"mysql", "root@tcp(shop)/", "mysql|shop:3306|", "root"},
	} {
		got := TargetOf(tc.driver, tc.conn)
		if got.Key != tc.key || got.User != tc.user {
			t.Errorf("TargetOf(%q) = %+v, want key %q user %q", tc.conn, got, tc.key, tc.user)
		}
	}
}

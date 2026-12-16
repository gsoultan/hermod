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

package sql

import "testing"

// MySQL refuses LIMIT inside an IN subquery, so the batch has to be chosen
// through a derived table. Run with:
//
//	HERMOD_INTEGRATION=1 MYSQL_DSN='root:pw@tcp(127.0.0.1:3306)/' \
//	go test -tags integration ./internal/storage/sql/ -run FormSubmissionsOnMySQL
func TestPurgingFormSubmissionsOnMySQL(t *testing.T) {
	db := mysqlPlatformDB(t)
	st := NewSQLStorage(db, "mysql").(*sqlStorage)
	if err := st.Init(t.Context()); err != nil {
		t.Fatal(err)
	}
	checkFormSubmissionPurge(t, st, "")
}

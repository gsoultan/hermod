// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package sql

import (
	"net/url"
	"strings"
)

// mysqlPlatformSQLMode is MariaDB's default sql_mode without the
// NO_AUTO_CREATE_USER MySQL 8 no longer has: strict, and accepting a zero
// date. The quotes are part of the value; the driver sends it as written.
const mysqlPlatformSQLMode = "'STRICT_TRANS_TABLES,ERROR_FOR_DIVISION_BY_ZERO,NO_ENGINE_SUBSTITUTION'"

// PlatformDSN returns the connection string to open the platform database
// with, for the database/sql driver name Hermod uses.
//
// On MySQL and MariaDB it sets two things the documented connection string,
// user:pass@tcp(localhost:3306)/hermod, leaves out:
//
//   - parseTime=true. Without it the driver returns DATETIME columns as text,
//     which cannot be scanned into the time.Time and sql.NullTime fields every
//     table here reads. Nothing in Hermod reads a date from the platform
//     database as text, so it is set whatever the string says.
//   - sql_mode, unless the string names one. MySQL 8's default has
//     NO_ZERO_DATE, so an unset time, which the driver sends as 0000-00-00 as
//     go-sql-driver did, was refused with error 1292 and a workflow saved
//     without a creation time could not be saved. MariaDB's default has no
//     NO_ZERO_DATE and accepts it; this is that mode, strict as both
//     defaults are, so the two engines behave alike. It is read back as the
//     zero time, as SQLite and PostgreSQL return it.
//
// Every other driver's string is returned as given.
func PlatformDSN(driver, dsn string) string {
	if driver != "mysql" {
		return dsn
	}
	head, query := dsn, ""
	slash := strings.LastIndexByte(dsn, '/')
	if q := strings.IndexByte(dsn[slash+1:], '?'); q >= 0 {
		head, query = dsn[:slash+1+q], dsn[slash+1+q+1:]
	}
	values, err := url.ParseQuery(query)
	if err != nil {
		// Left for the driver to refuse: it says why without echoing the
		// string, which holds the password.
		return dsn
	}
	values.Set("parseTime", "true")
	if !values.Has("sql_mode") {
		values.Set("sql_mode", mysqlPlatformSQLMode)
	}
	return head + "?" + values.Encode()
}

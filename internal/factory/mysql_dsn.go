// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package factory

import (
	"net"
	"net/url"
)

// mysqlDSN builds a MySQL or MariaDB DSN from a connector's fields, in the
// form go-sql-driver's FormatDSN wrote and the "mysql" driver still reads:
// user:password@tcp(host:port)/dbname.
//
// The user and password are written exactly as typed: the DSN form takes them
// raw, up to the last '@', and the driver never unescapes them. They used to go
// through url.QueryEscape, which turned a password such as "p@ss!w0rd" into
// "p%40ss%21w0rd", and the server refused every connection.
func mysqlDSN(host, port, user, password, dbname string) string {
	var credentials string
	if user != "" {
		credentials = user
		if password != "" {
			credentials += ":" + password
		}
		credentials += "@"
	}
	return credentials + "tcp(" + net.JoinHostPort(host, port) + ")/" + url.PathEscape(dbname)
}

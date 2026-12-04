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

	"github.com/go-sql-driver/mysql"
)

// mysqlDSN builds a MySQL or MariaDB DSN from a connector's fields.
//
// The driver's own formatter is used because it writes the user and password
// exactly as typed: the DSN form takes them raw, up to the last '@', and the
// driver never unescapes them. They used to go through url.QueryEscape, which
// turned a password such as "p@ss!w0rd" into "p%40ss%21w0rd", and the server
// refused every connection.
func mysqlDSN(host, port, user, password, dbname string) string {
	cfg := mysql.NewConfig()
	cfg.User = user
	cfg.Passwd = password
	cfg.Net = "tcp"
	cfg.Addr = net.JoinHostPort(host, port)
	cfg.DBName = dbname
	return cfg.FormatDSN()
}

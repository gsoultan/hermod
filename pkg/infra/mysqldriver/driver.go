// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

// Package mysqldriver registers caduceus's MySQL driver under the name
// Hermod opens MySQL and MariaDB by, "mysql", which every driver-keyed rule in
// Hermod uses (sqlutil.CanonicalDriver, the storage queries, the advisor).
// Import it for its side effect wherever sql.Open("mysql", ...) is called.
//
// It reads connection strings and returns values as go-sql-driver/mysql did,
// which Hermod used before: see Normalize and the hooks.
package mysqldriver

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"slices"

	"github.com/gsoultan/caduceus/mysql"
	"github.com/gsoultan/caduceus/mysql/stdlib"

	"github.com/gsoultan/hermod/pkg/infra/sqlcompat"
)

// Names are the database/sql driver names this package registers.
var Names = []string{"mysql"}

func init() {
	registered := sql.Drivers()
	for _, name := range Names {
		if !slices.Contains(registered, name) {
			sql.Register(name, Driver{})
		}
	}
}

// Driver is caduceus's database/sql MySQL driver behind go-sql-driver's
// connection-string defaults and value shapes.
type Driver struct{}

var _ driver.DriverContext = Driver{}

// Open opens one connection to dsn.
func (d Driver) Open(dsn string) (driver.Conn, error) {
	connector, err := d.OpenConnector(dsn)
	if err != nil {
		return nil, err
	}
	return connector.Connect(context.Background())
}

// OpenConnector parses dsn once for every connection database/sql opens.
func (d Driver) OpenConnector(dsn string) (driver.Connector, error) {
	normalized, opts := Normalize(dsn)
	inner, err := stdlib.Driver{}.OpenConnector(normalized)
	if err != nil {
		return nil, err
	}
	return sqlcompat.NewConnector(inner, hooks(opts), d), nil
}

// ParseConfig reads dsn, normalized, as caduceus's MySQL configuration: the
// address, user and password a binlog reader needs.
func ParseConfig(dsn string) (*mysql.Config, error) {
	normalized, _ := Normalize(dsn)
	return mysql.ParseConfig(normalized)
}

// ErrorCode is the server's error number when err carries one.
func ErrorCode(err error) (uint16, bool) {
	var e *mysql.Error
	if errors.As(err, &e) && e != nil {
		return e.Code, true
	}
	return 0, false
}

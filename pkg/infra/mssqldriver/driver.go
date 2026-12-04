// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

// Package mssqldriver registers caduceus's SQL Server driver under the names
// Hermod opens SQL Server by, "sqlserver" (what sqlutil.CanonicalDriver gives)
// and "mssql", both of which go-mssqldb registered. Import it for its side
// effect wherever sql.Open("sqlserver", ...) is called.
//
// It reads connection strings as go-mssqldb, which Hermod used before, did:
// see Normalize.
package mssqldriver

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"slices"

	"github.com/gsoultan/caduceus/mssql"
	"github.com/gsoultan/caduceus/mssql/stdlib"

	"github.com/gsoultan/hermod/pkg/infra/sqlcompat"
)

// Names are the database/sql driver names this package registers.
var Names = []string{"sqlserver", "mssql"}

func init() {
	registered := sql.Drivers()
	for _, name := range Names {
		if !slices.Contains(registered, name) {
			sql.Register(name, Driver{})
		}
	}
}

// Driver is caduceus's database/sql SQL Server driver behind go-mssqldb's
// connection-string defaults.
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
	inner, err := stdlib.Driver{}.OpenConnector(Normalize(dsn))
	if err != nil {
		return nil, err
	}
	return sqlcompat.NewConnector(inner, hooks(), d), nil
}

// ErrorNumber is the server's error number when err carries one.
func ErrorNumber(err error) (int32, bool) {
	var e *mssql.Error
	if errors.As(err, &e) && e != nil {
		return e.Number, true
	}
	return 0, false
}

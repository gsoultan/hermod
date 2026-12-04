// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

// Package sqlcompat wraps a database/sql driver so that the values it reads
// and the arguments it binds keep the shapes another driver gave them.
//
// Hermod moved MySQL, SQL Server and ClickHouse from go-sql-driver/mysql,
// microsoft/go-mssqldb and clickhouse-go to caduceus. Every stored workflow,
// every downstream consumer and every snapshot already written was shaped by
// the old drivers: a MySQL DATETIME arrived as "2024-01-02 03:04:05", not as a
// time.Time. A Hooks value says, per driver, what to put back; the wrapper is
// otherwise a pass-through.
package sqlcompat

import (
	"context"
	"database/sql/driver"
)

// Hooks are a driver's compatibility rules. Either may be nil.
type Hooks struct {
	// Arg returns the value to bind in place of v, and whether it replaced it.
	Arg func(v any) (any, bool)
	// Result is called once per result set with the inner driver's rows and
	// returns what to do to each row it reads, or nil to leave rows alone.
	// prepared says the result came from a prepared statement or a query
	// with arguments, which MySQL's drivers read in its binary protocol.
	Result func(rows driver.Rows, prepared bool) RowFixer
	// TypeName, if set, rewrites the database type name a column reports.
	TypeName func(name string) string
}

// RowFixer rewrites one row read by Next, in place.
type RowFixer func(dest []driver.Value) error

// Connector wraps another driver's connector.
type Connector struct {
	inner  driver.Connector
	hooks  Hooks
	driver driver.Driver
}

var _ driver.Connector = (*Connector)(nil)

// NewConnector wraps inner; drv is what Driver reports.
func NewConnector(inner driver.Connector, hooks Hooks, drv driver.Driver) *Connector {
	return &Connector{inner: inner, hooks: hooks, driver: drv}
}

// Connect opens one connection through the inner connector.
func (c *Connector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.inner.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return &Conn{inner: conn, hooks: &c.hooks}, nil
}

// Driver is the driver that opened this connector.
func (c *Connector) Driver() driver.Driver { return c.driver }

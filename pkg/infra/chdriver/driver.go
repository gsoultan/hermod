// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

// Package chdriver registers caduceus's ClickHouse driver under the name
// Hermod opens ClickHouse by through database/sql, "clickhouse", and holds
// what the native ClickHouse source and sink need to read connection strings
// and values as clickhouse-go, which Hermod used before, did.
package chdriver

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/gsoultan/caduceus/clickhouse"
	"github.com/gsoultan/caduceus/clickhouse/stdlib"

	"github.com/gsoultan/hermod/pkg/infra/sqlcompat"
)

// Names are the database/sql driver names this package registers.
var Names = []string{"clickhouse"}

func init() {
	registered := sql.Drivers()
	for _, name := range Names {
		if !slices.Contains(registered, name) {
			sql.Register(name, Driver{})
		}
	}
}

// dropped are clickhouse-go parameters caduceus neither reads nor ignores; it
// would send each to the server as a setting, which refuses an unknown one.
var dropped = []string{"compress_level", "http_proxy", "http_path", "tls_server_name"}

// Normalize rewrites a clickhouse-go connection string into one caduceus
// reads with the same meaning. clickhouse-go took several hosts, "a:9000,b:9000",
// and failed over between them; caduceus connects to one, so the first is
// kept, which is the one clickhouse-go tried first.
func Normalize(dsn string) string {
	u, err := url.Parse(firstHost(dsn))
	if err != nil {
		return dsn
	}
	q := u.Query()
	for _, key := range dropped {
		q.Del(key)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// firstHost keeps the first of a comma-separated host list. It works on the
// text, because url.Parse refuses "a:9000,b:9000" as a port.
func firstHost(dsn string) string {
	scheme, rest, ok := strings.Cut(dsn, "://")
	if !ok {
		return dsn
	}
	end := strings.IndexAny(rest, "/?")
	if end < 0 {
		end = len(rest)
	}
	authority := rest[:end]
	userinfo := ""
	if at := strings.LastIndexByte(authority, '@'); at >= 0 {
		userinfo, authority = authority[:at+1], authority[at+1:]
	}
	first, _, found := strings.Cut(authority, ",")
	if !found {
		return dsn
	}
	return scheme + "://" + userinfo + first + rest[end:]
}

// ParseConfig reads dsn, normalized, as caduceus's ClickHouse configuration.
func ParseConfig(dsn string) (*clickhouse.Config, error) {
	return clickhouse.ParseConfig(Normalize(dsn))
}

// TrimDecimal writes a Decimal's text as clickhouse-go did, through
// shopspring/decimal: without trailing zeros, "123.45" for a Decimal(18, 3)
// that caduceus writes "123.450", and "100" for "100.00".
func TrimDecimal(s string) string {
	if !strings.Contains(s, ".") {
		return s
	}
	s = strings.TrimRight(s, "0")
	return strings.TrimSuffix(s, ".")
}

// IsDecimal reports whether a column of type t holds a Decimal.
func IsDecimal(t string) bool {
	base, _ := unwrap(t)
	return strings.HasPrefix(base, "Decimal")
}

// Driver is caduceus's database/sql ClickHouse driver behind clickhouse-go's
// connection strings and value shapes.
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
	return sqlcompat.NewConnector(inner, sqlcompat.Hooks{Arg: bindArg, Result: fixer}, d), nil
}

// bindArg binds a bool as 1 or 0 and the zero time as the epoch, as
// clickhouse-go did: a bool written to a String column was "1", and the zero
// time, out of DateTime's range, the epoch rather than a wrapped 2036.
func bindArg(v any) (any, bool) {
	switch x := v.(type) {
	case bool:
		if x {
			return uint8(1), true
		}
		return uint8(0), true
	case time.Time:
		if x.IsZero() {
			return epoch, true
		}
	}
	return v, false
}

// fixer trims Decimal text as clickhouse-go wrote it.
func fixer(rows driver.Rows, _ bool) sqlcompat.RowFixer {
	named, ok := rows.(driver.RowsColumnTypeDatabaseTypeName)
	if !ok {
		return nil
	}
	var decimals []int
	for i := range rows.Columns() {
		if IsDecimal(named.ColumnTypeDatabaseTypeName(i)) {
			decimals = append(decimals, i)
		}
	}
	if len(decimals) == 0 {
		return nil
	}
	return func(dest []driver.Value) error {
		for _, i := range decimals {
			switch v := dest[i].(type) {
			case string:
				dest[i] = TrimDecimal(v)
			case []byte:
				dest[i] = TrimDecimal(string(v))
			}
		}
		return nil
	}
}

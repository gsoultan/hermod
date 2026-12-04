// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package chdriver

import (
	"context"
	"net"
	"strconv"

	"github.com/gsoultan/caduceus/clickhouse"
)

// NewPool opens a native caduceus pool on a clickhouse-go connection string.
func NewPool(ctx context.Context, dsn string) (*clickhouse.Pool, error) {
	config, err := ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	return clickhouse.NewPoolConfig(ctx, &clickhouse.PoolConfig{ConnConfig: config})
}

// Value is v, read from a column of type typ, in the shape clickhouse-go gave
// it Hermod: a Decimal's text without trailing zeros, and bytes as a string.
func Value(typ string, v any) any {
	switch t := v.(type) {
	case string:
		if IsDecimal(typ) {
			return TrimDecimal(t)
		}
	case []byte:
		if IsDecimal(typ) {
			return TrimDecimal(string(t))
		}
		return string(t)
	}
	return v
}

// Record reads the current row of rows into a map keyed by column name.
func Record(rows *clickhouse.Rows) map[string]any {
	columns := rows.Columns()
	record := make(map[string]any, len(columns))
	for i, col := range columns {
		record[col.Name] = Value(col.Type, rows.Value(i))
	}
	return record
}

// NewPoolAddr opens a native caduceus pool on host:port as the default user,
// as clickhouse-go's Options{Addr, Auth{Database}} did.
func NewPoolAddr(ctx context.Context, addr, database string) (*clickhouse.Pool, error) {
	return clickhouse.NewPoolConfig(ctx, &clickhouse.PoolConfig{ConnConfig: addrConfig(addr, database)})
}

// addrConfig reads addr as clickhouse-go did: no address is localhost:9000.
func addrConfig(addr, database string) *clickhouse.Config {
	if addr == "" {
		return &clickhouse.Config{Host: "localhost", Port: 9000, Database: database}
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return &clickhouse.Config{Host: addr, Database: database}
	}
	n, _ := strconv.Atoi(port)
	return &clickhouse.Config{Host: host, Port: n, Database: database}
}

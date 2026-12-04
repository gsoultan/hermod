// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package sqlcompat

import (
	"context"
	"database/sql/driver"
)

// Stmt wraps a prepared statement so the rows it returns are wrapped too.
type Stmt struct {
	inner driver.Stmt
	hooks *Hooks
}

var (
	_ driver.StmtExecContext  = (*Stmt)(nil)
	_ driver.StmtQueryContext = (*Stmt)(nil)
)

// Close closes the inner statement.
func (s *Stmt) Close() error { return s.inner.Close() }

// NumInput is the inner statement's.
func (s *Stmt) NumInput() int { return s.inner.NumInput() }

// Exec runs the statement.
func (s *Stmt) Exec(args []driver.Value) (driver.Result, error) {
	return s.ExecContext(context.Background(), named(args))
}

// Query runs the statement.
func (s *Stmt) Query(args []driver.Value) (driver.Rows, error) {
	return s.QueryContext(context.Background(), named(args))
}

// ExecContext runs the statement on the inner driver.
func (s *Stmt) ExecContext(ctx context.Context, args []driver.NamedValue) (driver.Result, error) {
	if e, ok := s.inner.(driver.StmtExecContext); ok {
		return e.ExecContext(ctx, args)
	}
	//lint:ignore SA1019 the inner driver offers nothing newer
	return s.inner.Exec(values(args)) //nolint:staticcheck // the inner driver offers nothing newer
}

// QueryContext runs the statement on the inner driver and wraps its rows.
func (s *Stmt) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	var (
		rows driver.Rows
		err  error
	)
	if q, ok := s.inner.(driver.StmtQueryContext); ok {
		rows, err = q.QueryContext(ctx, args)
	} else {
		//lint:ignore SA1019 the inner driver offers nothing newer
		rows, err = s.inner.Query(values(args)) //nolint:staticcheck // the inner driver offers nothing newer
	}
	if err != nil {
		return nil, err
	}
	return wrapRows(rows, s.hooks, true), nil
}

func named(args []driver.Value) []driver.NamedValue {
	out := make([]driver.NamedValue, len(args))
	for i, v := range args {
		out[i] = driver.NamedValue{Ordinal: i + 1, Value: v}
	}
	return out
}

func values(args []driver.NamedValue) []driver.Value {
	out := make([]driver.Value, len(args))
	for i, nv := range args {
		out[i] = nv.Value
	}
	return out
}

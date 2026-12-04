// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package sqlcompat_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"io"
	"testing"

	"github.com/gsoultan/hermod/pkg/infra/sqlcompat"
)

// fakeConn answers every query with two result sets of one row each and
// remembers the last arguments it was given.
type fakeConn struct{ args []driver.NamedValue }

func (c *fakeConn) Prepare(string) (driver.Stmt, error) { return nil, driver.ErrSkip }
func (c *fakeConn) Close() error                        { return nil }
func (c *fakeConn) Begin() (driver.Tx, error)           { return nil, driver.ErrSkip }
func (c *fakeConn) PrepareContext(context.Context, string) (driver.Stmt, error) {
	return nil, driver.ErrSkip
}
func (c *fakeConn) BeginTx(context.Context, driver.TxOptions) (driver.Tx, error) {
	return nil, driver.ErrSkip
}
func (c *fakeConn) CheckNamedValue(*driver.NamedValue) error { return nil }
func (c *fakeConn) ExecContext(_ context.Context, _ string, args []driver.NamedValue) (driver.Result, error) {
	c.args = args
	return driver.RowsAffected(1), nil
}
func (c *fakeConn) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	return &fakeRows{sets: [][]driver.Value{{"first"}, {"second"}}}, nil
}

type fakeRows struct {
	sets [][]driver.Value
	set  int
	read bool
}

func (r *fakeRows) Columns() []string                     { return []string{"c"} }
func (r *fakeRows) Close() error                          { return nil }
func (r *fakeRows) HasNextResultSet() bool                { return r.set+1 < len(r.sets) }
func (r *fakeRows) ColumnTypeDatabaseTypeName(int) string { return "OLD" }
func (r *fakeRows) NextResultSet() error {
	if !r.HasNextResultSet() {
		return io.EOF
	}
	r.set++
	r.read = false
	return nil
}
func (r *fakeRows) Next(dest []driver.Value) error {
	if r.read {
		return io.EOF
	}
	r.read = true
	copy(dest, r.sets[r.set])
	return nil
}

type fakeConnector struct{ conn *fakeConn }

func (f fakeConnector) Connect(context.Context) (driver.Conn, error) { return f.conn, nil }
func (f fakeConnector) Driver() driver.Driver                        { return nil }

func TestHooksApplyToArgumentsRowsAndTypeNames(t *testing.T) {
	conn := &fakeConn{}
	results := 0
	hooks := sqlcompat.Hooks{
		Arg: func(v any) (any, bool) {
			if s, ok := v.(string); ok {
				return "bound:" + s, true
			}
			return v, false
		},
		// A fixer is built per result set: the second set must not reuse the
		// first's, as a fixer decided from column types would be wrong there.
		Result: func(driver.Rows, bool) sqlcompat.RowFixer {
			results++
			n := results
			return func(dest []driver.Value) error {
				dest[0] = dest[0].(string) + "#" + string(rune('0'+n))
				return nil
			}
		},
		TypeName: func(string) string { return "NEW" },
	}
	db := sql.OpenDB(sqlcompat.NewConnector(fakeConnector{conn}, hooks, nil))
	defer db.Close()

	if _, err := db.ExecContext(t.Context(), "x", "a", 2); err != nil {
		t.Fatal(err)
	}
	if conn.args[0].Value != "bound:a" || conn.args[1].Value != 2 {
		t.Errorf("args %v", conn.args)
	}

	rows, err := db.QueryContext(t.Context(), "q")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	types, _ := rows.ColumnTypes()
	if got := types[0].DatabaseTypeName(); got != "NEW" {
		t.Errorf("type name %q", got)
	}
	var got []string
	for {
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			got = append(got, s)
		}
		if !rows.NextResultSet() {
			break
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "first#1" || got[1] != "second#2" {
		t.Errorf("rows %v", got)
	}
}

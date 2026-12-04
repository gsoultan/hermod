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
	"database/sql/driver"
	"io"
	"reflect"
)

// Rows wraps a result. It reads through Next, never the inner driver's
// column scanner, so that every value passes the RowFixer before
// database/sql converts it.
type Rows struct {
	inner    driver.Rows
	hooks    *Hooks
	prepared bool
	fix      RowFixer
}

var (
	_ driver.RowsNextResultSet              = (*Rows)(nil)
	_ driver.RowsColumnTypeDatabaseTypeName = (*Rows)(nil)
	_ driver.RowsColumnTypeNullable         = (*Rows)(nil)
	_ driver.RowsColumnTypeScanType         = (*Rows)(nil)
	_ driver.RowsColumnTypeLength           = (*Rows)(nil)
	_ driver.RowsColumnTypePrecisionScale   = (*Rows)(nil)
)

func wrapRows(inner driver.Rows, hooks *Hooks, prepared bool) driver.Rows {
	r := &Rows{inner: inner, hooks: hooks, prepared: prepared}
	r.reset()
	return r
}

func (r *Rows) reset() {
	r.fix = nil
	if r.hooks.Result != nil {
		r.fix = r.hooks.Result(r.inner, r.prepared)
	}
}

// Inner is the wrapped result.
func (r *Rows) Inner() driver.Rows { return r.inner }

// Columns are the inner result's.
func (r *Rows) Columns() []string { return r.inner.Columns() }

// Close closes the inner result.
func (r *Rows) Close() error { return r.inner.Close() }

// Next reads a row and applies the RowFixer to it.
func (r *Rows) Next(dest []driver.Value) error {
	if err := r.inner.Next(dest); err != nil {
		return err
	}
	if r.fix != nil {
		return r.fix(dest)
	}
	return nil
}

// HasNextResultSet is the inner result's.
func (r *Rows) HasNextResultSet() bool {
	if n, ok := r.inner.(driver.RowsNextResultSet); ok {
		return n.HasNextResultSet()
	}
	return false
}

// NextResultSet moves to the next result, whose columns get a fixer of
// their own.
func (r *Rows) NextResultSet() error {
	n, ok := r.inner.(driver.RowsNextResultSet)
	if !ok {
		return io.EOF
	}
	if err := n.NextResultSet(); err != nil {
		return err
	}
	r.reset()
	return nil
}

// ColumnTypeDatabaseTypeName is the inner result's, through Hooks.TypeName.
func (r *Rows) ColumnTypeDatabaseTypeName(i int) string {
	t, ok := r.inner.(driver.RowsColumnTypeDatabaseTypeName)
	if !ok {
		return ""
	}
	if r.hooks.TypeName != nil {
		return r.hooks.TypeName(t.ColumnTypeDatabaseTypeName(i))
	}
	return t.ColumnTypeDatabaseTypeName(i)
}

// ColumnTypeNullable is the inner result's.
func (r *Rows) ColumnTypeNullable(i int) (nullable, ok bool) {
	if t, has := r.inner.(driver.RowsColumnTypeNullable); has {
		return t.ColumnTypeNullable(i)
	}
	return false, false
}

// ColumnTypeScanType is the inner result's.
func (r *Rows) ColumnTypeScanType(i int) reflect.Type {
	if t, ok := r.inner.(driver.RowsColumnTypeScanType); ok {
		return t.ColumnTypeScanType(i)
	}
	return reflect.TypeFor[any]()
}

// ColumnTypeLength is the inner result's.
func (r *Rows) ColumnTypeLength(i int) (int64, bool) {
	if t, ok := r.inner.(driver.RowsColumnTypeLength); ok {
		return t.ColumnTypeLength(i)
	}
	return 0, false
}

// ColumnTypePrecisionScale is the inner result's.
func (r *Rows) ColumnTypePrecisionScale(i int) (precision, scale int64, ok bool) {
	if t, has := r.inner.(driver.RowsColumnTypePrecisionScale); has {
		return t.ColumnTypePrecisionScale(i)
	}
	return 0, 0, false
}

// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package options

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/gsoultan/hermod/pkg/infra/sqlutil"
)

// queryDatabase runs a read-only query and makes an option of each row.
//
// The query must read and nothing else (one SELECT or WITH statement, by
// sqlutil.StatementMayWrite), and it runs in a read-only transaction that is
// always rolled back, so neither a mistake nor a crafted query can change
// data through a form.
func queryDatabase(ctx context.Context, db *sql.DB, driver string, s Source) ([]Option, error) {
	if sqlutil.StatementMayWrite(driver, s.Query) {
		return nil, errors.New("the query must be a single SELECT that only reads")
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("opening a read-only transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.QueryContext(ctx, s.Query)
	if err != nil {
		return nil, fmt.Errorf("running the query: %w", err)
	}
	defer func() { _ = rows.Close() }()
	return readRows(rows, s)
}

func readRows(rows *sql.Rows, s Source) ([]Option, error) {
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	vi, err := columnIndex(cols, s.ValueColumn, 0)
	if err != nil {
		return nil, err
	}
	li, err := columnIndex(cols, s.LabelColumn, vi)
	if err != nil {
		return nil, err
	}
	cells := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range cells {
		ptrs[i] = &cells[i]
	}
	out := []Option{}
	seen := map[string]bool{}
	for rows.Next() && len(out) < MaxOptions {
		if err := rows.Scan(ptrs...); err != nil {
			return nil, fmt.Errorf("reading a row: %w", err)
		}
		out = add(out, seen, cellText(cells[vi]), cellText(cells[li]))
	}
	return out, rows.Err()
}

// columnIndex finds a column by name, case-insensitively; an empty name
// takes the fallback.
func columnIndex(cols []string, name string, fallback int) (int, error) {
	if name == "" {
		if len(cols) == 0 {
			return 0, errors.New("the query returned no columns")
		}
		return fallback, nil
	}
	for i, c := range cols {
		if strings.EqualFold(c, name) {
			return i, nil
		}
	}
	return 0, fmt.Errorf("the query has no column %q (it returned %s)", name, strings.Join(cols, ", "))
}

func cellText(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case []byte:
		return string(x)
	case string:
		return x
	}
	return fmt.Sprint(v)
}

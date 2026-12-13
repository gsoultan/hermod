// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package postgres

import (
	"context"
	"fmt"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/message"
	"github.com/gsoultan/hermod/pkg/infra/sqlutil"
)

type returningKey struct{}

// returnedRow holds the row a write returned, for WriteAnswer.
type returnedRow struct{ row map[string]any }

// withReturning asks the writes made on ctx to return the row they wrote.
func withReturning(ctx context.Context) (context.Context, *returnedRow) {
	slot := &returnedRow{}
	return context.WithValue(ctx, returningKey{}, slot), slot
}

func returningFrom(ctx context.Context) *returnedRow {
	slot, _ := ctx.Value(returningKey{}).(*returnedRow)
	return slot
}

// WriteAnswer writes msg as Write does and returns the row as the database
// stored it: defaults, generated ids and triggers' changes included. It
// implements hermod.AnsweringSink, for a sink node that continues after its
// write. A write that stored nothing (an upsert whose only columns are the
// key, finding the row already there; a delete) answers with no row.
func (s *PostgresSink) WriteAnswer(ctx context.Context, msg hermod.Message) (map[string]any, error) {
	ctx, slot := withReturning(ctx)
	if err := s.Write(ctx, msg); err != nil {
		return nil, err
	}
	return slot.row, nil
}

// AnswerField is where the row goes when the workflow names no field.
func (s *PostgresSink) AnswerField() string { return "row" }

// exec runs a write. Asked for the row (withReturning), it adds RETURNING *
// and keeps the first row it returns; otherwise it is a plain Exec.
func (s *PostgresSink) exec(ctx context.Context, executor pgExecutor, query string, args ...any) error {
	slot := returningFrom(ctx)
	if slot == nil {
		_, err := executor.Exec(ctx, query, args...)
		return err
	}
	rows, err := executor.Query(ctx, query+" RETURNING *", args...)
	if err != nil || rows == nil {
		return err
	}
	defer rows.Close()
	if rows.Next() {
		fields := rows.Fields()
		values, err := sqlutil.DecodePGRow(fields, rows.RawValues())
		if err != nil {
			return fmt.Errorf("reading the written row: %w", err)
		}
		row := make(map[string]any, len(fields))
		for i, f := range fields {
			row[f.Name] = values[i]
		}
		slot.row = message.SanitizeMap(row)
	}
	return rows.Err()
}

// PreviewAnswer is WriteAnswer in a transaction that is rolled back: the row
// the database would store, defaults and generated ids included, with nothing
// kept. A sequence still moves on, as it does for any rolled-back insert. It
// implements hermod.PreviewingSink.
func (s *PostgresSink) PreviewAnswer(ctx context.Context, msg hermod.Message) (map[string]any, error) {
	if err := s.Begin(ctx); err != nil {
		return nil, err
	}
	defer func() { _ = s.Rollback(context.WithoutCancel(ctx)) }()
	return s.WriteAnswer(ctx, msg)
}

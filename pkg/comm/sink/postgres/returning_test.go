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
	"strings"
	"testing"

	"github.com/gsoultan/caduceus"
	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/message"
	"github.com/gsoultan/hermod/pkg/infra/sqlutil"
)

// queryingExecutor records which call ran each statement.
type queryingExecutor struct {
	execs, queries []string
}

func (q *queryingExecutor) Exec(_ context.Context, sql string, _ ...any) (caduceus.CommandTag, error) {
	q.execs = append(q.execs, sql)
	return caduceus.CommandTag("INSERT 0 1"), nil
}
func (q *queryingExecutor) Query(_ context.Context, sql string, _ ...any) (*caduceus.Rows, error) {
	q.queries = append(q.queries, sql)
	return nil, nil
}
func (q *queryingExecutor) QueryRow(context.Context, string, ...any) *caduceus.Row { return nil }

var _ hermod.AnsweringSink = (*PostgresSink)(nil)

func returningMappings() []sqlutil.ColumnMapping {
	return []sqlutil.ColumnMapping{
		{SourceField: "id", TargetColumn: "order_id", IsPrimaryKey: true},
		{SourceField: "status", TargetColumn: "status"},
	}
}

// Asked for the row, every kind of write returns it; not asked, the statement
// is exactly what it was, so a sink nobody chains pays nothing.
func TestTheWrittenRowIsReturnedOnlyWhenAsked(t *testing.T) {
	for _, mode := range []string{"", "insert", "update"} {
		sink := NewPostgresSink("", "receipts", returningMappings(), true, "", "", "", mode, false, false)
		msg := message.AcquireMessage()
		msg.SetData("id", "ORD-1")
		msg.SetData("status", "paid")

		plain := &queryingExecutor{}
		if err := sink.applyOperation(t.Context(), plain, "receipts", msg); err != nil {
			t.Fatalf("%q: %v", mode, err)
		}
		if len(plain.queries) != 0 || len(plain.execs) != 1 || strings.Contains(plain.execs[0], "RETURNING") {
			t.Errorf("%q unasked: execs %q, queries %q", mode, plain.execs, plain.queries)
		}

		asked := &queryingExecutor{}
		ctx, _ := withReturning(t.Context())
		if err := sink.applyOperation(ctx, asked, "receipts", msg); err != nil {
			t.Fatalf("%q: %v", mode, err)
		}
		if len(asked.execs) != 0 || len(asked.queries) != 1 || !strings.HasSuffix(asked.queries[0], " RETURNING *") {
			t.Errorf("%q asked: execs %q, queries %q", mode, asked.execs, asked.queries)
		}
		msg.Release()
	}
}

func TestTheAnswerFieldIsRow(t *testing.T) {
	if f := (&PostgresSink{}).AnswerField(); f != "row" {
		t.Errorf("AnswerField = %q, want row", f)
	}
}

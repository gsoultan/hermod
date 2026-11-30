// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package sqlutil

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// A statement after the run's transaction has ended.
//
// A preview's transaction is bound to the request, which has a time limit, but
// its nodes run on a context of their own and go on after the limit. Once the
// request ended, database/sql rolled the transaction back underneath the run,
// and the next statement failed with
//
//	preview: recover from the previous statement's error:
//	sql: transaction has already been committed or rolled back
//
// which blames a statement that never failed and hides why the work was gone.
// ---------------------------------------------------------------------------

var errRunLimit = errors.New("the preview ran past its time limit")

// endRun cancels the run's request with cause and waits until database/sql has
// rolled the transaction back, which it does on a goroutine of its own.
func endRun(t *testing.T, cancel context.CancelCauseFunc, tx *sql.Tx) {
	t.Helper()
	cancel(errRunLimit)
	deadline := time.Now().Add(5 * time.Second)
	for {
		_, err := tx.ExecContext(context.Background(), "SELECT 1")
		if errors.Is(err, sql.ErrTxDone) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the transaction was not rolled back after the request ended: %v", err)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func assertRunEnded(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("a statement ran on a transaction that was already rolled back")
	}
	if !errors.Is(err, errRunLimit) {
		t.Errorf("the error does not carry why the run ended: %v", err)
	}
	if strings.Contains(err.Error(), "previous statement") {
		t.Errorf("the error blames a previous statement that never failed: %v", err)
	}
	if !strings.Contains(err.Error(), "rolled back") {
		t.Errorf("the error does not say the run's work was rolled back: %v", err)
	}
}

// On PostgreSQL every statement settles the previous one's savepoint first.
// That is where the misleading "recover from the previous statement's error"
// came from: RELEASE failed because the transaction was gone, and so did the
// ROLLBACK TO that followed.
func TestSandboxStatementAfterTheRunEndedSaysWhy(t *testing.T) {
	db := newSandboxDB(t)
	base, cancel := context.WithCancelCause(t.Context())
	defer cancel(nil)
	tx, err := beginSandboxTx(base, db, "sqlite")
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer tx.discard()
	// SQLite has SAVEPOINT and RELEASE, so it stands in for PostgreSQL here.
	tx.stmtGuard = true

	if _, err := tx.ExecContext(t.Context(), "INSERT INTO orders (code) VALUES ('first')"); err != nil {
		t.Fatalf("first statement: %v", err)
	}
	endRun(t, cancel, tx.tx)

	_, err = tx.ExecContext(t.Context(), "INSERT INTO orders (code) VALUES ('second')")
	assertRunEnded(t, err)

	rows, err := tx.QueryContext(t.Context(), "SELECT count(*) FROM orders")
	if err == nil {
		defer func() { _ = rows.Close() }()
		t.Fatalf("a query ran on a transaction that was already rolled back: %v", rows.Err())
	}
	assertRunEnded(t, err)

	_, err = tx.BeginTx(t.Context(), nil)
	assertRunEnded(t, err)
}

// Without the savepoint guard the statement reached database/sql and came back
// as its bare ErrTxDone, which says nothing about the preview.
func TestSandboxFirstStatementAfterTheRunEndedSaysWhy(t *testing.T) {
	db := newSandboxDB(t)
	base, cancel := context.WithCancelCause(t.Context())
	defer cancel(nil)
	sb := NewSandbox(base)
	defer func() { _ = sb.Rollback() }()
	ctx := WithSandbox(t.Context(), sb)

	q, err := Use(ctx, db, "sqlite")
	if err != nil {
		t.Fatalf("Use: %v", err)
	}
	endRun(t, cancel, q.(*sandboxTx).tx)

	_, err = q.ExecContext(ctx, "INSERT INTO orders (code) VALUES ('late')")
	assertRunEnded(t, err)
	if n := countOrders(t, db, "code = 'late'"); n != 0 {
		t.Errorf("a statement after the run ended wrote %d row(s) to the table", n)
	}
}

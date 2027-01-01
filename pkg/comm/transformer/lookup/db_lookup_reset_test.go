// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package lookup

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/infra/sqlutil"
)

// --- a lookup sent on a connection something in between had already dropped ---
//
// Reported Dec 2026 on a DB Lookup behind PgBouncer:
//
//	failed to execute lookup query: read tcp 10.0.0.189:47822->10.0.0.171:6432:
//	read: connection reset by peer
//
// A pooled connection that a firewall, NAT or PgBouncer has forgotten looks
// healthy until something is sent on it, so the check the driver makes when
// the pool hands it out passes and the query itself gets the reset. The
// message failed although a new connection would have answered it, and the
// error told the operator nothing about what to do.

func resetByPeer() error {
	return &net.OpError{Op: "read", Net: "tcp", Err: fmt.Errorf("read: %w", syscall.ECONNRESET)}
}

// staleDriver's connections opened before healed is set reset on first use.
type staleDriver struct {
	healed     atomic.Bool
	opened     atomic.Int32
	queries    atomic.Int32
	refuseDial atomic.Bool
	// answer is what a query on a live connection returns as its error.
	answer error
	// midRead makes the reset arrive while the rows are read, not before.
	midRead bool
}

func (d *staleDriver) Open(string) (driver.Conn, error) {
	if d.refuseDial.Load() {
		return nil, &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}
	}
	d.opened.Add(1)
	return &staleConn{d: d, stale: !d.healed.Load()}, nil
}

type staleConn struct {
	d     *staleDriver
	stale bool
	dead  bool
}

func (c *staleConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("no prepare") }
func (c *staleConn) Close() error                        { return nil }
func (c *staleConn) Begin() (driver.Tx, error)           { return nil, errors.New("no transactions") }
func (c *staleConn) IsValid() bool                       { return !c.dead }

func (c *staleConn) Ping(context.Context) error {
	if c.stale {
		c.dead = true
		return driver.ErrBadConn
	}
	return nil
}

func (c *staleConn) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	c.d.queries.Add(1)
	if c.stale {
		c.dead = true
		if c.d.midRead {
			return &staleRows{err: resetByPeer()}, nil
		}
		return nil, resetByPeer()
	}
	if c.d.answer != nil {
		return nil, c.d.answer
	}
	return &staleRows{}, nil
}

type staleRows struct {
	err  error
	done bool
}

func (*staleRows) Columns() []string { return []string{"status"} }
func (*staleRows) Close() error      { return nil }
func (r *staleRows) Next(dest []driver.Value) error {
	if r.err != nil {
		return r.err
	}
	if r.done {
		return io.EOF
	}
	r.done = true
	dest[0] = "shipped"
	return nil
}

var staleDriverSeq atomic.Int32

// newStaleRegistry is a source whose pool holds idle connections that all
// reset on first use. Connections opened afterwards work.
func newStaleRegistry(t *testing.T, d *staleDriver, idle int) *fullFakeRegistry {
	t.Helper()
	name := fmt.Sprintf("hermod-lookup-stale-%d", staleDriverSeq.Add(1))
	sql.Register(name, d)
	db, err := sql.Open(name, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(20)
	db.SetMaxIdleConns(10)
	var held []*sql.Conn
	for range idle {
		c, err := db.Conn(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, c)
	}
	for _, c := range held {
		_ = c.Close()
	}
	d.healed.Store(true)
	return &fullFakeRegistry{db: db, source: storage.Source{
		ID: "src1", Name: "orders", Type: "postgres", Config: hermod.StringMap{"use_cdc": "false"},
	}}
}

func staleCtx(t *testing.T, reg *fullFakeRegistry) context.Context {
	return context.WithValue(t.Context(), hermod.RegistryKey, reg)
}

func staleQueryConfig(sqlText string) map[string]any {
	return tableLookupConfig(map[string]any{"mode": "query", "queryTemplate": sqlText})
}

// Every idle connection is dead, not just the one the lookup got: whatever
// dropped one for being idle dropped its neighbours too. A retry that takes
// the next one from the pool gets the same reset.
func TestLookupReconnectsWhenItsPooledConnectionWasReset(t *testing.T) {
	for name, cfg := range map[string]map[string]any{
		"table mode": tableLookupConfig(nil),
		"query mode": staleQueryConfig("SELECT status FROM delivery_order_items WHERE id = {{id}}"),
	} {
		for _, midRead := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/midRead=%v", name, midRead), func(t *testing.T) {
				d := &staleDriver{midRead: midRead}
				reg := newStaleRegistry(t, d, 8)
				if err := runHungLookup(staleCtx(t, reg), t, cfg); err != nil {
					t.Fatalf("a new connection would have answered, but the lookup failed: %v", err)
				}
				if got := d.queries.Load(); got != 2 {
					t.Errorf("the query was sent %d times, want 2: once on the dead connection, once on a live one", got)
				}
			})
		}
	}
}

// The batched path sends its query from the batcher, and is covered too.
func TestBatchedLookupReconnects(t *testing.T) {
	d := &staleDriver{}
	reg := newStaleRegistry(t, d, 3)
	ctx := context.WithValue(staleCtx(t, reg), hermod.NodeIDKey, "n1")
	err := runHungLookup(ctx, t, tableLookupConfig(map[string]any{"use_batching": true, "onMiss": "passthrough"}))
	if err != nil {
		t.Fatalf("batched lookup did not reconnect: %v", err)
	}
	if got := d.queries.Load(); got != 2 {
		t.Errorf("the query was sent %d times, want 2", got)
	}
}

// A lookup's custom SQL can write (INSERT ... RETURNING). The reset does not
// say whether the server ran it, so running it again could write twice.
func TestLookupThatMayWriteIsNotRunAgain(t *testing.T) {
	d := &staleDriver{}
	reg := newStaleRegistry(t, d, 1)
	err := runHungLookup(staleCtx(t, reg), t, staleQueryConfig("INSERT INTO audit (id) VALUES ({{id}}) RETURNING id"))
	if err == nil {
		t.Fatal("the lookup reported success")
	}
	if got := d.queries.Load(); got != 1 {
		t.Errorf("a statement that writes was sent %d times", got)
	}
	diag := hermod.DiagnosisOf(err)
	if diag == nil || diag.Kind != hermod.DiagnosisConnectionLost {
		t.Fatalf("diagnosis = %+v, want a lost connection", diag)
	}
	if len(diag.Steps) == 0 || !strings.Contains(diag.Steps[0].Title, "Check whether the change was made") {
		t.Errorf("steps = %+v, want checking for the write first", diag.Steps)
	}
}

// When reconnecting fails too, the error says in plain words what happened
// and what to do, and keeps the driver's cause for whoever wants it.
func TestLookupThatCannotReconnectSaysWhatToDo(t *testing.T) {
	d := &staleDriver{}
	reg := newStaleRegistry(t, d, 2)
	d.refuseDial.Store(true)
	err := runHungLookup(staleCtx(t, reg), t, tableLookupConfig(nil))
	if err == nil {
		t.Fatal("the lookup reported success")
	}
	if !errors.Is(err, syscall.ECONNREFUSED) || !errors.Is(err, syscall.ECONNRESET) {
		t.Errorf("the error lost a cause: %v", err)
	}
	for _, want := range []string{"the connection to the database was cut", "tried again on a new connection", "Check that the database"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error does not say %q: %v", want, err)
		}
	}
	if strings.HasPrefix(err.Error(), "failed to execute lookup query") {
		t.Errorf("the error still opens with the driver's words: %v", err)
	}
	diag := hermod.DiagnosisOf(err)
	if diag == nil || diag.Kind != hermod.DiagnosisConnectionLost {
		t.Fatalf("diagnosis = %+v, want a lost connection", diag)
	}
	if len(diag.Steps) < 2 || diag.Steps[0].Kind != hermod.StepCheckDatabase {
		t.Errorf("steps = %+v, want checking the database first", diag.Steps)
	}
}

// The second attempt's own answer is the lookup's answer: a query the server
// refuses is reported as that, not as a lost connection.
func TestLookupReportsWhatTheNewConnectionAnswered(t *testing.T) {
	refused := errors.New("relation does not exist")
	d := &staleDriver{answer: refused}
	reg := newStaleRegistry(t, d, 1)
	err := runHungLookup(staleCtx(t, reg), t, tableLookupConfig(nil))
	if !errors.Is(err, refused) || hermod.DiagnosisOf(err) != nil {
		t.Errorf("err = %v, want the server's own answer and no diagnosis", err)
	}
}

// An ordinary failure is not repeated.
func TestLookupDoesNotRepeatAnOrdinaryFailure(t *testing.T) {
	d := &staleDriver{answer: errors.New("syntax error")}
	reg := newStaleRegistry(t, d, 0)
	if err := runHungLookup(staleCtx(t, reg), t, tableLookupConfig(nil)); err == nil {
		t.Fatal("the lookup reported success")
	}
	if got := d.queries.Load(); got != 1 {
		t.Errorf("a query the server refused was sent %d times", got)
	}
}

// In a preview the query runs inside the preview's transaction, which died
// with the connection: nothing can be repeated on its own.
func TestPreviewLookupDoesNotRetryOutsideItsTransaction(t *testing.T) {
	err := lostConnection(sqlutil.WithSandbox(t.Context(), sqlutil.NewSandbox(t.Context())), resetByPeer(), nil)
	if !strings.Contains(err.Error(), "run the preview again") {
		t.Errorf("a preview's lost connection does not say to run it again: %v", err)
	}
}

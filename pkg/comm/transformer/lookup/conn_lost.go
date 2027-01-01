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
	"errors"
	"fmt"
	"net"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/infra/sqlutil"
)

// queryRows runs a lookup's statement on db and reads every row.
//
// A pooled connection that a firewall, NAT or PgBouncer dropped while it was
// idle looks healthy until something is sent on it, so the query is what finds
// out: "read: connection reset by peer". When the connection goes away under a
// statement that only reads, it is run once more on a connection that has just
// answered a ping. One that may write is not: the reset does not say whether
// the server had already run it.
func (u poolUse) queryRows(ctx context.Context, db sqlutil.Querier, driver, query string, args []any) ([]map[string]any, error) {
	out, err := scanQuery(ctx, db, query, args)
	if err == nil || ctx.Err() != nil || !sqlutil.ConnectionLost(err) {
		return out, u.queryError(err)
	}
	if u.pool == nil || sqlutil.StatementMayWrite(driver, query) {
		return nil, lostConnection(ctx, err, nil)
	}

	conn, again := sqlutil.LiveConn(ctx, u.pool)
	if again == nil {
		defer func() { _ = conn.Close() }()
		out, again = scanQuery(ctx, conn, query, args)
		if again == nil {
			noteReconnected(ctx, err)
			return out, nil
		}
		if !sqlutil.ConnectionLost(again) {
			// The new connection worked, so this is the query's own answer.
			return nil, u.queryError(again)
		}
	}
	if ctx.Err() != nil || errors.Is(sqlutil.MarkBusy(again), hermod.ErrBusy) {
		// Out of time, or the server has no room for a new connection: both
		// are reported, and waited out, as they are for any lookup.
		return nil, u.queryError(again)
	}
	return nil, lostConnection(ctx, err, again)
}

// scanError is a failure while a lookup's rows were being read.
type scanError struct{ err error }

func (e *scanError) Error() string { return e.err.Error() }
func (e *scanError) Unwrap() error { return e.err }

func scanQuery(ctx context.Context, db sqlutil.Querier, query string, args []any) ([]map[string]any, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out, err := sqlutil.ScanRows(rows)
	if err == nil {
		err = rows.Err()
	}
	if err != nil {
		return nil, &scanError{err}
	}
	return out, nil
}

func (u poolUse) queryError(err error) error {
	if err == nil {
		return nil
	}
	if s, ok := errors.AsType[*scanError](err); ok {
		return fmt.Errorf("failed to scan lookup results: %w", s.err)
	}
	return fmt.Errorf("failed to execute lookup query: %w", u.explain(sqlutil.MarkBusy(err)))
}

// noteReconnected logs that a lookup got its answer on a second connection.
// The message succeeded, so nothing else would show that something keeps
// dropping the source's idle connections.
func noteReconnected(ctx context.Context, cause error) {
	provider, ok := ctx.Value(hermod.RegistryKey).(interface{ Logger() hermod.Logger })
	if !ok {
		return
	}
	logger := provider.Logger()
	if logger == nil {
		return
	}
	nodeID, _ := ctx.Value(hermod.NodeIDKey).(string)
	logger.Info("db_lookup: the database connection had been cut, so the lookup ran again on a new one",
		"error", cause.Error(), "node_id", nodeID)
}

// lostConnection is the error for a lookup whose connection went away and that
// has no answer: in words for the log, and laid out for the Runs tab and the
// dead letters page. again is why the second attempt failed, nil when there
// was none.
func lostConnection(ctx context.Context, err, again error) error {
	d := &hermod.Diagnosis{
		Kind:     hermod.DiagnosisConnectionLost,
		Headline: "The connection to the database was cut",
		Facts:    []hermod.DiagnosisFact{{Label: "Connection", Value: "Connection closed before the answer arrived", State: hermod.FactErr}},
	}
	if at := remoteAddr(err); at != "" {
		d.Details = append(d.Details, hermod.DiagnosisFact{Label: "Database address", Value: at})
	}

	if again != nil {
		d.Summary = "The database, or PgBouncer or a firewall in front of it, closed the connection while the lookup waited for its answer. " +
			"Hermod tried again on a new connection, and that failed too."
		d.Facts = append(d.Facts, hermod.DiagnosisFact{Label: "Second try", Value: "Second try on a new connection failed", State: hermod.FactErr})
		d.Steps = []hermod.DiagnosisStep{checkUpStep(), poolerLogStep(), replayStep()}
		return &hermod.Diagnosed{Diagnosis: d, Err: fmt.Errorf("db_lookup: the connection to the database was cut before it answered. "+
			"Hermod tried again on a new connection and that failed too. Check that the database, and PgBouncer if you use it, "+
			"is running and reachable from Hermod, then replay the message: %w (first try: %w)", again, err)}
	}

	if sqlutil.Sandboxed(ctx) {
		d.Summary = "The preview's connection closed, and its unsaved changes went with it. Nothing was written."
		d.Steps = []hermod.DiagnosisStep{{Kind: hermod.StepNote, Title: "Run the preview again",
			Detail: "It opens a new connection."}, checkUpStep()}
		return &hermod.Diagnosed{Diagnosis: d, Err: fmt.Errorf("db_lookup: the preview's connection to the database was cut. "+
			"Nothing was written; run the preview again: %w", err)}
	}

	d.Summary = "The connection closed while the lookup waited for its answer. Its query can change data, and Hermod cannot tell " +
		"whether the database ran it, so it did not run it a second time."
	d.Facts = append(d.Facts, hermod.DiagnosisFact{Label: "Second try", Value: "Not tried again: the query can change data", State: hermod.FactWarn})
	d.Steps = []hermod.DiagnosisStep{
		{Kind: hermod.StepCheckDatabase, Title: "Check whether the change was made",
			Detail: "Look in the table the query writes to. If the change is not there, replay the message."},
		{Kind: hermod.StepEditQuery, Title: "Use Execute SQL for queries that write",
			Detail: "Hermod reconnects by itself for a lookup that only reads."},
		poolerLogStep(),
	}
	return &hermod.Diagnosed{Diagnosis: d, Err: fmt.Errorf("db_lookup: the connection to the database was cut before it answered. "+
		"The query can change data, so Hermod did not run it again. Check whether the change was made, "+
		"and replay the message if it was not: %w", err)}
}

func checkUpStep() hermod.DiagnosisStep {
	return hermod.DiagnosisStep{Kind: hermod.StepCheckDatabase, Title: "Check that the database and PgBouncer are running",
		Detail: "Hermod's server must be able to reach them. If one was just restarted, wait until it is up."}
}

func poolerLogStep() hermod.DiagnosisStep {
	return hermod.DiagnosisStep{Kind: hermod.StepNote, Title: "If it keeps happening, find what closes the connection",
		Detail: "PgBouncer's log gives the reason at the time of the error. If it is an idle limit, in PgBouncer (client_idle_timeout) " +
			"or in a firewall, set the source's \"Close idle connections after\" to less than that limit."}
}

func replayStep() hermod.DiagnosisStep {
	return hermod.DiagnosisStep{Kind: hermod.StepNote, Title: "Replay the failed messages",
		Detail: "The lookup only reads, so running it again is safe. Failed messages are on the Dead letters page if the flow keeps them."}
}

func remoteAddr(err error) string {
	if op, ok := errors.AsType[*net.OpError](err); ok && op.Addr != nil {
		return op.Addr.String()
	}
	return ""
}

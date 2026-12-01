// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package advanced

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gsoultan/hermod/pkg/comm/transformer"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/transformer/core"
	"github.com/gsoultan/hermod/pkg/infra/dbactivity"
	"github.com/gsoultan/hermod/pkg/infra/evaluator"
	"github.com/gsoultan/hermod/pkg/infra/sqlutil"
)

func init() {
	transformer.Register("execute_sql", &ExecuteSQLTransformer{})
}

type ExecuteSQLTransformer struct{}

// dbByID is what execute_sql needs from the registry.
type dbByID interface {
	GetOrOpenDBByID(ctx context.Context, id string) (*sql.DB, string, error)
}

func (t *ExecuteSQLTransformer) Transform(ctx context.Context, msg hermod.Message, config map[string]any) (hermod.Message, error) {
	if msg == nil {
		return nil, nil
	}

	registry, ok := ctx.Value(hermod.RegistryKey).(dbByID)

	if !ok {
		return msg, errors.New("registry not found in context or does not implement GetOrOpenDBByID")
	}

	sourceID, _ := config["sourceId"].(string)
	queryTemplate, _ := config["queryTemplate"].(string)

	// An error, not a silent pass-through. This transformer exists to write
	// rows; a node missing either field used to write none and report success,
	// which leaves the pipeline green and the table empty -- the one outcome
	// nothing downstream can detect.
	if sourceID == "" || queryTemplate == "" {
		return msg, fmt.Errorf("execute_sql: incomplete config (sourceId=%q, queryTemplate=%q)",
			sourceID, queryTemplate)
	}

	timeout, err := execSQLTimeout(config)
	if err != nil {
		return msg, err
	}
	if timeout > 0 {
		// Covers getting the pool as well as the statement: a step stuck
		// waiting for a connection is as stuck as one waiting for a lock.
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	out, err := t.run(ctx, registry, msg, config, sourceID, queryTemplate)
	// A step that waited for a slot never reached the database, and its own
	// error says so; "no answer from the database" would be wrong about it.
	if timeout > 0 && errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, hermod.ErrBusy) {
		err = fmt.Errorf("execute_sql: no answer from the database within %s: %w", timeout, err)
	}
	return out, err
}

// execSQLTimeout is the node's optional time limit. Empty means none.
func execSQLTimeout(config map[string]any) (time.Duration, error) {
	s := strings.TrimSpace(core.GetConfigString(config, "timeout"))
	if s == "" {
		return 0, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("execute_sql: timeout %q is not a positive duration such as %q", s, "30s")
	}
	return d, nil
}

// run gets the database and runs the statement on ctx.
func (t *ExecuteSQLTransformer) run(ctx context.Context, registry dbByID, msg hermod.Message, config map[string]any, sourceID, queryTemplate string) (hermod.Message, error) {
	// No CDC guard here, deliberately, and it is worth saying why because
	// db_lookup and batch_sql both have one.
	//
	// Theirs is about read load: a per-message query against a database that is
	// also serving logical replication puts that load exactly where it hurts.
	// That argument holds whatever table is being read, so a blanket refusal is
	// right for them.
	//
	// A write is a different question. The danger is not load, it is feeding the
	// stream the source is reading -- and whether that happens depends entirely
	// on whether the target table is in the publication, which nothing in this
	// config can tell us. Writing to an audit table that the publication does not
	// include is an ordinary, correct thing to do against a CDC database, and a
	// blanket refusal would break it. The workflow validator already declined
	// this for the same reason; see TestValidateWorkflowLeavesExecuteSQLAlone in
	// internal/workflow/transport/http. Refusing here and not there would also
	// mean a workflow that validates clean and then fails on every message.
	pool, driver, err := registry.GetOrOpenDBByID(ctx, sourceID)
	if err != nil {
		return msg, fmt.Errorf("failed to get database for execute_sql: %w", err)
	}
	// In a preview this is the run's transaction, rolled back when the run
	// ends: the write is seen by the nodes after this one and never committed.
	db, err := sqlutil.Use(ctx, pool, driver)
	if err != nil {
		return msg, fmt.Errorf("execute_sql: %w", err)
	}

	// Resolved through the message, not through its data map. The map is the
	// after-image of a CDC message, so a literal walk of it cannot answer
	// `after.x`, `operation` or `meta.k` -- paths every other template in
	// Hermod accepts. Here the cost of missing one is a write that binds NULL
	// and changes nothing, forever, which is exactly what the note below is
	// about.
	b := sqlutil.ParameterizeTemplateWith(driver, queryTemplate, sqlutil.Resolver(evaluator.MessageResolver(msg)))
	if b.Err != nil {
		return msg, b.Err
	}

	// A token that resolved to nothing is bound as NULL, which is deliberate:
	// an optional message field is a legitimate reason for a path to be empty,
	// and on a write NULL is the fail-safe direction -- a WHERE that matches no
	// rows rather than one that matches too many. But a typo looks exactly the
	// same, and then the statement runs and changes nothing, forever, silently.
	// The two cannot be told apart automatically, so this is a choice the node
	// makes rather than one made for it. Default stays as it was.
	if strings.EqualFold(strings.TrimSpace(core.GetConfigString(config, "onUnresolved")), "fail") && len(b.Unresolved) > 0 {
		return msg, fmt.Errorf("execute_sql: template variable(s) resolved to nothing on this message: %s",
			strings.Join(b.Unresolved, ", "))
	}

	sqlText, args := b.SQL, b.Args
	if strings.TrimSpace(sqlText) == "" {
		return msg, errors.New("empty queryTemplate after processing")
	}

	end, err := beginStatement(ctx, pool, sqlText)
	if err != nil {
		return msg, err
	}
	defer end()

	// A statement that hands rows back -- INSERT ... RETURNING, UPDATE ... OUTPUT
	// -- has to be run as a query, because ExecContext has nowhere to put them.
	// That is opt-in rather than detected: a node that never named a field keeps
	// the message it was given, so a RETURNING clause that has been there all
	// along does not start adding a field to messages a sink already maps.
	if resultField := strings.TrimSpace(core.GetConfigString(config, "resultField")); resultField != "" {
		return msg, t.queryInto(ctx, db, msg, config, resultField, sqlText, args)
	}

	res, err := db.ExecContext(ctx, sqlText, args...)
	if err != nil {
		// A server with no room refuses before running anything, so that
		// one answer is busy and is waited out; see sqlutil.MarkBusy.
		return msg, fmt.Errorf("failed to execute SQL: %w", sqlutil.MarkBusy(err))
	}

	// Optionally store affected rows
	if targetField, ok := config["affectedRowsField"].(string); ok && targetField != "" {
		rows, _ := res.RowsAffected()
		msg.SetData(targetField, rows)
	}

	return msg, nil
}

// queryInto runs the statement as a query and writes the rows it returns into
// resultField: the first row as an object, or every row as a list when
// resultRows is "all". The shape follows the setting and never the row count,
// so a template written against one message holds for the next.
func (t *ExecuteSQLTransformer) queryInto(ctx context.Context, db sqlutil.Querier, msg hermod.Message, config map[string]any, resultField, sqlText string, args []any) error {
	rows, err := db.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return fmt.Errorf("failed to execute SQL: %w", sqlutil.MarkBusy(err))
	}
	defer func() { _ = rows.Close() }()

	// No columns means no result set: the statement ran and returned nothing to
	// read, which is not the same as returning zero rows.
	cols, err := rows.Columns()
	if err != nil {
		return fmt.Errorf("failed to execute SQL: %w", err)
	}

	// Read to the end, not to the row cap. Some drivers report a refused write
	// only once the result is read, and closing a cursor the statement is still
	// feeding is how a write gets cancelled halfway.
	kept, total, err := sqlutil.ScanRowsCounted(rows)
	if err == nil {
		err = rows.Err()
	}
	if err != nil {
		return fmt.Errorf("failed to execute SQL: %w", err)
	}

	// Always written, even when nothing came back. Leaving the field alone would
	// hand downstream whatever was already under that name.
	switch {
	case strings.EqualFold(strings.TrimSpace(core.GetConfigString(config, "resultRows")), "all"):
		list := make([]any, len(kept))
		for i, row := range kept {
			list[i] = row
		}
		msg.SetData(resultField, list)
	case len(kept) > 0:
		msg.SetData(resultField, kept[0])
	default:
		msg.SetData(resultField, nil)
	}

	// Every row a RETURNING statement touches is a row it returns, so the count
	// of rows read is the count affected. Without a result set there is nothing
	// to count on this path, and a 0 would contradict the row just written.
	if targetField, ok := config["affectedRowsField"].(string); ok && targetField != "" && len(cols) > 0 {
		msg.SetData(targetField, total)
	}

	return nil
}

// beginStatement takes one of the bulk slots the source's database allows, so
// the rest of its connections stay free for lookups, and records the step as
// running there. A preview runs on its own transaction, not the pool, and a
// database Hermod does not track has no gate; both get a no-op.
//
// Running out of time while waiting is busy: the statement never reached the
// database, so it is safe to wait out and run again, unlike a statement that
// timed out while running.
//
// The statement is recorded with its values as parameters, never bound, so a
// step that waits behind it can have its plan read (dbactivity.Explain).
// slotHoldersNamed is how many of the bulk slots' holders a refused step names.
const slotHoldersNamed = 3

func beginStatement(ctx context.Context, pool *sql.DB, statement string) (func(), error) {
	d := dbactivity.OfPool(pool)
	if d == nil || sqlutil.Sandboxed(ctx) {
		return func() {}, nil
	}
	end, err := d.Begin(ctx, dbactivity.Query{
		Kind:       dbactivity.SQLStep,
		WorkflowID: stepWorkflow(ctx),
		NodeID:     contextString(ctx, hermod.NodeIDKey),
		Statement:  statement,
		Pool:       pool,
	})
	if err != nil {
		holders := d.LongestBulk(slotHoldersNamed, 0)
		now := time.Now()
		return nil, &hermod.Busy{Err: fmt.Errorf("execute_sql: waited for one of the %d connections Hermod lets "+
			"source polls and SQL steps hold on this database at once, the rest being kept free for lookups; "+
			"it waits its turn and runs once one is free: %w", d.Limit(), err),
			Holders: dbactivity.Holders(holders, now), Explain: d.Explainer(holders, now)}
	}
	return end, nil
}

// stepWorkflow is the workflow the step runs for: StepWorkflowKey, which
// every transformation carries, or WorkflowIDKey where only that is set.
func stepWorkflow(ctx context.Context) string {
	if wf := contextString(ctx, hermod.StepWorkflowKey); wf != "" {
		return wf
	}
	return contextString(ctx, hermod.WorkflowIDKey)
}

func contextString(ctx context.Context, key any) string {
	s, _ := ctx.Value(key).(string)
	return s
}

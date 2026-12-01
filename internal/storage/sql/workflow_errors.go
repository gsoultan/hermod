// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package sql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gsoultan/hermod/internal/storage"
)

var _ storage.WorkflowErrorStore = (*sqlStorage)(nil)

// AddWorkflowErrors merges each problem into its row: read, merge, then
// update, or insert when there is no row yet. One engine runs a workflow at a
// time across the cluster, so a problem has one writer; an insert that still
// loses a race merges into the row that won.
func (s *sqlStorage) AddWorkflowErrors(ctx context.Context, errs []storage.WorkflowError) error {
	var all []error
	for _, add := range errs {
		if err := s.addWorkflowError(ctx, add); err != nil {
			all = append(all, err)
		}
	}
	return errors.Join(all...)
}

func (s *sqlStorage) addWorkflowError(ctx context.Context, add storage.WorkflowError) error {
	for range 2 {
		cur, err := s.GetWorkflowError(ctx, add.ID)
		switch {
		case errors.Is(err, storage.ErrNotFound):
			row := storage.MergeWorkflowError(storage.WorkflowError{}, add)
			if _, err := s.exec(ctx, s.queries.get(QueryInsertWorkflowError), workflowErrorInsertArgs(row)...); err == nil {
				return nil
			}
			continue // someone inserted it first: merge into theirs
		case err != nil:
			return err
		}
		row := storage.MergeWorkflowError(cur, add)
		_, err = s.exec(ctx, s.queries.get(QueryUpdateWorkflowError),
			row.Headline, row.Error, nullable(row.Diagnosis), row.Count, row.FirstFailedAt.UTC(), row.LastFailedAt.UTC(),
			row.LastMessageID, row.DeadLettered, row.Traced, nullTime(row.FixedAt), nullable(row.FixedBy), row.ID)
		if err != nil {
			return fmt.Errorf("saving workflow error %s: %w", row.ID, err)
		}
		return nil
	}
	return fmt.Errorf("saving workflow error %s: the row kept changing", add.ID)
}

func workflowErrorInsertArgs(e storage.WorkflowError) []any {
	return []any{e.ID, e.VHost, e.WorkflowID, nullable(e.NodeID), nullable(e.SinkID), e.Kind, e.CauseKey,
		e.Headline, e.Error, nullable(e.Diagnosis), e.Count, e.FirstFailedAt.UTC(), e.LastFailedAt.UTC(),
		e.LastMessageID, e.DeadLettered, e.Traced, nullTime(e.FixedAt), nullable(e.FixedBy)}
}

func nullTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UTC()
}

func (s *sqlStorage) GetWorkflowError(ctx context.Context, id string) (storage.WorkflowError, error) {
	rows, err := s.query(ctx, s.queries.get(QuerySelectWorkflowErrors)+" WHERE id = ?", id)
	if err != nil {
		return storage.WorkflowError{}, fmt.Errorf("reading workflow error %s: %w", id, err)
	}
	found, err := scanWorkflowErrors(rows)
	if err != nil {
		return storage.WorkflowError{}, fmt.Errorf("reading workflow error %s: %w", id, err)
	}
	if len(found) == 0 {
		return storage.WorkflowError{}, storage.ErrNotFound
	}
	return found[0], nil
}

func (s *sqlStorage) ListWorkflowErrors(ctx context.Context, f storage.WorkflowErrorFilter) ([]storage.WorkflowError, error) {
	var where []string
	var args []any
	if vhosts := storage.WithSharedVHosts(f.VHosts); vhosts != nil {
		where = append(where, "vhost IN ("+strings.TrimSuffix(strings.Repeat("?, ", len(vhosts)), ", ")+")")
		for _, v := range vhosts {
			args = append(args, v)
		}
	}
	if f.Open {
		where = append(where, "fixed_at IS NULL")
	}
	if !f.Since.IsZero() {
		where = append(where, "last_failed_at >= ?")
		args = append(args, f.Since.UTC())
	}
	if f.WorkflowID != "" {
		where = append(where, "workflow_id = ?")
		args = append(args, f.WorkflowID)
	}
	q := s.queries.get(QuerySelectWorkflowErrors)
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 500
	}
	page, pageArgs := s.pageClause(limit, 0)
	rows, err := s.query(ctx, q+" ORDER BY last_failed_at DESC, id"+page, append(args, pageArgs...)...)
	if err != nil {
		return nil, fmt.Errorf("listing workflow errors: %w", err)
	}
	out, err := scanWorkflowErrors(rows)
	if err != nil {
		return nil, fmt.Errorf("listing workflow errors: %w", err)
	}
	return out, nil
}

func scanWorkflowErrors(rows *sql.Rows) ([]storage.WorkflowError, error) {
	defer func() { _ = rows.Close() }()
	out := []storage.WorkflowError{}
	for rows.Next() {
		var e storage.WorkflowError
		var vhost, nodeID, sinkID, kind, cause, headline, errText, diag, msgID, fixedBy sql.NullString
		var count sql.NullInt64
		var dead, traced sql.NullBool
		var first, last, fixed any
		if err := rows.Scan(&e.ID, &vhost, &e.WorkflowID, &nodeID, &sinkID, &kind, &cause, &headline, &errText, &diag,
			&count, &first, &last, &msgID, &dead, &traced, &fixed, &fixedBy); err != nil {
			return nil, err
		}
		e.VHost, e.NodeID, e.SinkID, e.Kind, e.CauseKey = vhost.String, nodeID.String, sinkID.String, kind.String, cause.String
		e.Headline, e.Error, e.Diagnosis, e.LastMessageID, e.FixedBy = headline.String, errText.String, diag.String, msgID.String, fixedBy.String
		e.Count, e.DeadLettered, e.Traced = count.Int64, dead.Bool, traced.Bool
		e.FirstFailedAt, e.LastFailedAt = utcOrZero(first), utcOrZero(last)
		e.FixedAt = utcOrZero(fixed)
		out = append(out, e)
	}
	return out, rows.Err()
}

func utcOrZero(v any) time.Time {
	if t := coerceTime(v); !t.IsZero() {
		return t.UTC()
	}
	return time.Time{}
}

func (s *sqlStorage) FixWorkflowError(ctx context.Context, id, by string, at time.Time) error {
	res, err := s.exec(ctx, s.queries.get(QueryFixWorkflowError), at.UTC(), nullable(by), id)
	if err != nil {
		return fmt.Errorf("marking workflow error %s fixed: %w", id, err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return storage.ErrNotFound
	}
	return nil
}

func (s *sqlStorage) PurgeWorkflowErrors(ctx context.Context, cutoff time.Time) (int64, error) {
	res, err := s.exec(ctx, s.queries.get(QueryPurgeWorkflowErrors), cutoff.UTC())
	if err != nil {
		return 0, fmt.Errorf("purging workflow errors: %w", err)
	}
	return res.RowsAffected()
}

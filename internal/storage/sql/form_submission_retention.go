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
	"time"

	"github.com/gsoultan/hermod/internal/storage"
)

// purgeCompletedFormSubmissions picks its batch through a derived table:
// MySQL refuses LIMIT in an IN subquery, and refuses a subquery on the table
// being deleted from unless it is materialised first. PostgreSQL and SQLite
// accept the same form.
const purgeCompletedFormSubmissions = "DELETE FROM form_submissions WHERE id IN (" +
	"SELECT id FROM (SELECT id FROM form_submissions WHERE status = ? AND timestamp < ? " +
	"ORDER BY timestamp LIMIT ?) AS batch)"

// PurgeCompletedFormSubmissions implements storage.FormSubmissionPurger.
func (s *sqlStorage) PurgeCompletedFormSubmissions(ctx context.Context, before time.Time, limit int) (int64, error) {
	if limit <= 0 {
		return 0, nil
	}
	var deleted int64
	err := s.execWithRetry(ctx, func() error {
		res, err := s.exec(ctx, purgeCompletedFormSubmissions, storage.FormSubmissionCompleted, before, limit)
		if err != nil {
			return err
		}
		deleted, err = res.RowsAffected()
		return err
	})
	return deleted, err
}

var _ storage.FormSubmissionPurger = (*sqlStorage)(nil)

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
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/gsoultan/hermod/internal/storage"
)

func (s *sqlStorage) GetAISettings(ctx context.Context, vhost string) (storage.AISettings, error) {
	var spec, by sql.NullString
	var revision sql.NullInt64
	var updated sql.NullTime
	err := s.queryRow(ctx, s.queries.get(QueryGetAISettings), vhost).Scan(&spec, &revision, &by, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return storage.AISettings{}, storage.ErrNotFound
	}
	if err != nil {
		return storage.AISettings{}, fmt.Errorf("reading the AI settings of vhost %q: %w", vhost, err)
	}
	out := storage.AISettings{VHost: vhost, Revision: revision.Int64, UpdatedBy: by.String, UpdatedAt: updated.Time}
	if err := json.Unmarshal([]byte(spec.String), &out.Settings); err != nil {
		return storage.AISettings{}, fmt.Errorf("the AI settings of vhost %q are unreadable: %w", vhost, err)
	}
	return out, nil
}

// PutAISettings replaces the row only at the revision the caller read. The
// first save inserts it; when two race to insert, the loser finds the
// winner's row there and is told so.
func (s *sqlStorage) PutAISettings(ctx context.Context, a storage.AISettings) error {
	if err := storage.ValidateAISettings(a); err != nil {
		return err
	}
	raw, err := json.Marshal(a.Settings)
	if err != nil {
		return fmt.Errorf("encoding the AI settings of vhost %q: %w", a.VHost, err)
	}
	now := time.Now().UTC()
	if a.Revision == 0 {
		_, err := s.exec(ctx, s.queries.get(QueryInsertAISettings), a.VHost, string(raw), 1, a.UpdatedBy, now)
		if err == nil {
			return nil
		}
		if _, getErr := s.GetAISettings(ctx, a.VHost); getErr == nil {
			return storage.ErrAISettingsConflict
		}
		return fmt.Errorf("saving the AI settings of vhost %q: %w", a.VHost, err)
	}
	res, err := s.exec(ctx, s.queries.get(QueryUpdateAISettings), string(raw), a.Revision+1, a.UpdatedBy, now, a.VHost, a.Revision)
	if err != nil {
		return fmt.Errorf("saving the AI settings of vhost %q: %w", a.VHost, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("saving the AI settings of vhost %q: %w", a.VHost, err)
	}
	if n == 0 {
		return storage.ErrAISettingsConflict
	}
	return nil
}

func (s *sqlStorage) DeleteAISettings(ctx context.Context, vhost string) error {
	if _, err := s.exec(ctx, s.queries.get(QueryDeleteAISettings), vhost); err != nil {
		return fmt.Errorf("deleting the AI settings of vhost %q: %w", vhost, err)
	}
	return nil
}

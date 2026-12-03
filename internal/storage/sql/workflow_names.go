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
	"strings"
)

// trimStoredWorkflowNames rewrites every workflow name saved with spaces around
// it and reports how many it rewrote. It is done here rather than with SQL's
// TRIM, which removes only spaces and not a tab or a newline pasted in with the
// name.
func (s *sqlStorage) trimStoredWorkflowNames(ctx context.Context) (int, error) {
	untrimmed, err := s.untrimmedWorkflowNames(ctx)
	if err != nil {
		return 0, err
	}
	rewritten := 0
	for id, name := range untrimmed {
		//nolint:gosec // the statement is a literal; the name and id are bound parameters.
		if _, err := s.db.ExecContext(ctx, s.prepareQuery("UPDATE workflows SET name = ? WHERE id = ?"), name, id); err != nil {
			return rewritten, err
		}
		rewritten++
	}
	return rewritten, nil
}

// untrimmedWorkflowNames maps the id of each workflow whose name has spaces
// around it to the name without them.
func (s *sqlStorage) untrimmedWorkflowNames(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, s.prepareQuery("SELECT id, name FROM workflows WHERE name IS NOT NULL")) //nolint:gosec // a literal statement with no input.
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	untrimmed := map[string]string{}
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		if trimmed := strings.TrimSpace(name); trimmed != name {
			untrimmed[id] = trimmed
		}
	}
	return untrimmed, rows.Err()
}

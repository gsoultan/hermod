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
)

type previewKey struct{}

// WithPreview marks the writes made on ctx as a preview: each runs in its
// transaction as usual, and Finish rolls it back instead of committing. A
// sink whose DDL commits implicitly (MySQL, Oracle) must check Previewing and
// skip creating, truncating or altering a table, or the DDL would commit the
// write with it.
func WithPreview(ctx context.Context) context.Context {
	return context.WithValue(ctx, previewKey{}, true)
}

// Previewing reports whether the writes made on ctx are a preview.
func Previewing(ctx context.Context) bool {
	on, _ := ctx.Value(previewKey{}).(bool)
	return on
}

// Finish ends a sink's write transaction: Commit, or Rollback in a preview.
func Finish(ctx context.Context, tx *sql.Tx) error {
	if Previewing(ctx) {
		return tx.Rollback()
	}
	return tx.Commit()
}

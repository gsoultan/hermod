// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package pgxutil

import "errors"

// SQLState is the SQLSTATE of the server error err wraps, or "" when it wraps
// none. caduceus's *wire.Error and pgx's *pgconn.PgError both report theirs
// through a SQLState method, so one check serves either driver.
//
// Errors are classified by code, never by message text: a server with a
// non-English lc_messages words them differently.
func SQLState(err error) string {
	var coded interface{ SQLState() string }
	if errors.As(err, &coded) {
		return coded.SQLState()
	}
	return ""
}

// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package mssqldriver

import (
	"time"

	"github.com/gsoultan/hermod/pkg/infra/sqlcompat"
)

// hooks are what SQL Server needs beyond the connection string. caduceus
// reads every type as go-mssqldb did, so rows pass through untouched.
func hooks() sqlcompat.Hooks { return sqlcompat.Hooks{Arg: bindTime} }

// bindTime keeps the wall time of a time.Time argument, as go-mssqldb stored
// it. go-mssqldb sent a time as datetimeoffset, which the server converts to
// datetime, datetime2, date or time by keeping the wall time at the value's
// own offset; caduceus sends datetime2 in UTC, which would store
// 03:04:05+07:00 as 20:04:05. Re-zoning the wall time to UTC stores 03:04:05
// again. Only a datetimeoffset column still differs: it now gets +00:00
// where it had the original offset.
func bindTime(v any) (any, bool) {
	t, ok := v.(time.Time)
	if !ok {
		return v, false
	}
	if _, offset := t.Zone(); offset == 0 {
		return v, false
	}
	y, mo, d := t.Date()
	h, mi, s := t.Clock()
	return time.Date(y, mo, d, h, mi, s, t.Nanosecond(), time.UTC), true
}

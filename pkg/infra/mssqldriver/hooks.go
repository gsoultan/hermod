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

	"github.com/gsoultan/caduceus/mssql"

	"github.com/gsoultan/hermod/pkg/infra/sqlcompat"
)

// hooks are what SQL Server needs beyond the connection string. caduceus
// reads every type as go-mssqldb did, so rows pass through untouched.
func hooks() sqlcompat.Hooks { return sqlcompat.Hooks{Arg: bindTime} }

// bindTime sends a time.Time argument as datetimeoffset with its own offset,
// as go-mssqldb did. A plain time.Time goes to caduceus as datetime2 in UTC,
// which stored 03:04:05+07:00 as 20:04:05 in a datetime column and with
// +00:00 in a datetimeoffset one. The server converts a datetimeoffset to
// datetime, datetime2, date or time by keeping its wall time.
func bindTime(v any) (any, bool) {
	t, ok := v.(time.Time)
	if !ok {
		return v, false
	}
	return mssql.DateTimeOffset(t), true
}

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
	"fmt"
	"net"
	"strings"
)

// Normalising a decoded value on the *native* read path.
//
// When PostgresSource and YugabyteSource read through pgx, three types reached
// messages as something no operator could write a field path against: time
// and interval as pgtype structs, and macaddr as base64 (net.HardwareAddr is a
// *named* []byte type, so a `val.([]byte)` assertion never matched it). Both
// sources now read through caduceus and DecodePGColumn, which gives time and
// interval as the server's text; this keeps the bytes and macaddr rules for
// the values codec.Natural produces.

// DecodePGXValue is the per-value rule applied to what codec.Natural produces.
//
// It subsumes the `[]byte -> string` conversion those call sites already did,
// so it is a drop-in for that line rather than an addition to it.
func DecodePGXValue(v any) any {
	switch t := v.(type) {
	case []byte:
		return string(t)
	case net.HardwareAddr:
		return t.String()
	}
	return v
}

// formatIntervalParts renders an interval, given as its three fields as the
// binary wire format carries them, the way PostgreSQL's own text output does.
// pgx's encoder did not: it rendered 14 months as "14 mon" where the server
// says "1 year 2 mons".
//
// Every rule here is taken from the server's output rather than from memory,
// including the one that looks like a bug: PostgreSQL pluralises on n != 1 and
// not on |n| != 1, so minus one year is "-1 years". The unit counts and the
// clock part carry their signs independently -- a day minus two hours is
// "1 day -02:00:00".
func formatIntervalParts(totalMonths, days int32, micros int64) string {
	// Go truncates integer division toward zero, which is what PostgreSQL does
	// here too: -14 months is -1 years and -2 mons, not -2 and +10.
	years, months := totalMonths/12, totalMonths%12

	var parts []string
	if years != 0 {
		parts = append(parts, fmt.Sprintf("%d year%s", years, pgPlural(years)))
	}
	if months != 0 {
		parts = append(parts, fmt.Sprintf("%d mon%s", months, pgPlural(months)))
	}
	if days != 0 {
		parts = append(parts, fmt.Sprintf("%d day%s", days, pgPlural(days)))
	}
	// A zero clock part is omitted when anything else is present, and is the
	// whole rendering when nothing is -- a zero interval is "00:00:00".
	if micros != 0 || len(parts) == 0 {
		parts = append(parts, formatMicrosAsClock(micros))
	}
	return strings.Join(parts, " ")
}

func pgPlural[T int32 | int64](n T) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// formatMicrosAsClock renders microseconds as PostgreSQL's HH:MM:SS[.ffffff].
//
// Hours are not wrapped at 24 -- an interval of 100 hours is "100:00:00" --
// and trailing zeros in the fraction are trimmed, so 1.5 seconds is
// "00:00:01.5" rather than "00:00:01.500000".
func formatMicrosAsClock(micros int64) string {
	sign := ""
	if micros < 0 {
		sign, micros = "-", -micros
	}

	const perSecond = 1000000
	hours := micros / (3600 * perSecond)
	micros %= 3600 * perSecond
	minutes := micros / (60 * perSecond)
	micros %= 60 * perSecond
	seconds := micros / perSecond
	frac := micros % perSecond

	out := fmt.Sprintf("%s%02d:%02d:%02d", sign, hours, minutes, seconds)
	if frac != 0 {
		out += "." + strings.TrimRight(fmt.Sprintf("%06d", frac), "0")
	}
	return out
}

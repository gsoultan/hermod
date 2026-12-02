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
	"net"
	"testing"
)

// Every expectation below is PostgreSQL 18.4's own text output, captured from
// the server rather than recalled:
//
//	SELECT interval '14 months'::text;  -- 1 year 2 mons
//	SELECT interval '-14 months'::text; -- -1 years -2 mons
//	SELECT '08:30:00'::time::text;      -- 08:30:00
//
// That matters because pgx's own text encoder is close but not the same:
// it renders the first as "14 mon" and the time as "08:30:00.000000". Using it
// would leave the two paths still disagreeing, just less visibly.
func TestFormatPGIntervalMatchesPostgres(t *testing.T) {
	tests := []struct {
		name string
		in   intervalParts
		want string
	}{
		{"1 day 02:00:00", intervalParts{Days: 1, Microseconds: 7200000000}, "1 day 02:00:00"},
		{"only months", intervalParts{Months: 14}, "1 year 2 mons"},
		{"one month", intervalParts{Months: 1}, "1 mon"},
		{"one year", intervalParts{Months: 12}, "1 year"},
		{"only days", intervalParts{Days: 3}, "3 days"},
		{"one day", intervalParts{Days: 1}, "1 day"},
		{"negative days", intervalParts{Days: -3}, "-3 days"},

		// The quirk worth having a case for: PostgreSQL pluralises on n != 1,
		// not on |n| != 1, so minus one year is "-1 years".
		{"negative months", intervalParts{Months: -14}, "-1 years -2 mons"},

		{"fractional seconds", intervalParts{Microseconds: 1500000}, "00:00:01.5"},
		{"negative seconds", intervalParts{Microseconds: -1000000}, "-00:00:01"},

		// Hours are not wrapped at 24 and the time part carries its own sign,
		// independently of the day count's.
		{"hours past a day", intervalParts{Microseconds: 360000000000}, "100:00:00"},
		{"day minus hours", intervalParts{Days: 1, Microseconds: -7200000000}, "1 day -02:00:00"},

		{"days and fractional time", intervalParts{Days: 3, Microseconds: 14706500000}, "3 days 04:05:06.5"},

		// A zero time part is omitted when anything else is present, and is the
		// whole rendering when nothing is.
		{"months and days, no time", intervalParts{Months: 14, Days: 3}, "1 year 2 mons 3 days"},
		{"zero", intervalParts{}, "00:00:00"},

		{"full mix", intervalParts{Months: 14, Days: 3, Microseconds: 14706000000}, "1 year 2 mons 3 days 04:05:06"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := formatIntervalParts(tc.in.Months, tc.in.Days, tc.in.Microseconds); got != tc.want {
				t.Errorf("formatIntervalParts = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestFormatPGTimeMatchesPostgres(t *testing.T) {
	tests := []struct {
		in   int64
		want string
	}{
		{30600000000, "08:30:00"},
		{30600123456, "08:30:00.123456"},
		{0, "00:00:00"},
		{86399000000, "23:59:59"},
		{1500000, "00:00:01.5"},
	}
	for _, tc := range tests {
		if got := formatMicrosAsClock(tc.in); got != tc.want {
			t.Errorf("formatMicrosAsClock(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// DecodePGXValue is what the native Postgres and Yugabyte read paths apply to
// every value pgx hands back. Before it, three types reached a message as
// something no operator could write a field path against: pgtype.Time and
// pgtype.Interval serialised as their structs --
// {"Microseconds":30600000000,"Valid":true} -- and a macaddr as base64,
// because net.HardwareAddr is a *named* []byte type and the source's
// `val.([]byte)` assertion does not match it.
func TestDecodePGXValueNormalisesTheLeakingTypes(t *testing.T) {
	mac, err := net.ParseMAC("08:00:2b:01:02:03")
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		in   any
		want any
	}{
		{"macaddr", mac, "08:00:2b:01:02:03"},

		// Unchanged: the []byte -> string conversion these call sites already
		// did, and everything pgx already decodes into a usable Go value.
		{"driver bytes", []byte("hi"), "hi"},
		{"string", "x", "x"},
		{"int", int32(7), int32(7)},
		{"nil", nil, nil},
		{"map from jsonb", map[string]any{"a": 1}, map[string]any{"a": 1}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := DecodePGXValue(tc.in)
			if m, ok := tc.want.(map[string]any); ok {
				gm, ok := got.(map[string]any)
				if !ok || len(gm) != len(m) {
					t.Fatalf("DecodePGXValue = %#v, want %#v", got, tc.want)
				}
				return
			}
			if got != tc.want {
				t.Errorf("DecodePGXValue(%#v) = %#v, want %#v", tc.in, got, tc.want)
			}
		})
	}
}

// intervalParts is an interval's three fields, as the wire carries them.
type intervalParts struct {
	Months       int32
	Days         int32
	Microseconds int64
}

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

import "strings"

// PostgreSQL array support for the generic database/sql read path.
//
// pgx's database/sql driver decodes json, jsonb, bool, the integer and float
// widths, date and the timestamps; everything else falls to its
// `default: var d string` case. So an array arrives as its text literal --
// "{1,2,3}" -- while the very same column read through pgx natively
// (PostgresSource.ExecuteSQL, and the source's snapshot and polling paths)
// arrives as a []any. Once it is a string, every path into it resolves to
// nothing, which is what a whole class of "the field is null" reports turn out
// to be.
//
// The parsing is caduceus's (codec.SplitArray), not a hand-rolled split on
// ",". A PostgreSQL array literal quotes elements containing commas, braces or
// quotes, escapes quotes inside them, and distinguishes an unquoted NULL
// element from the quoted four-character string "NULL". A hand parser gets
// those wrong quietly, and quietly wrong is the failure mode this change exists
// to remove. Each element is then decoded as the native read path decodes it
// (decodePGElement), so both paths agree element by element.

// arrayTypeElements maps the driver's name for an array type to the OID of
// its element type. The names are the ones caduceus's database/sql driver
// reports, which are pgx's.
var arrayTypeElements = map[string]uint32{
	"_BOOL": 16, "_BYTEA": 17, "_NAME": 19, "_INT8": 20, "_INT2": 21, "_INT4": 23,
	"_TEXT": 25, "_OID": 26, "_JSON": 114, "_FLOAT4": 700, "_FLOAT8": 701,
	"_BPCHAR": 1042, "_VARCHAR": 1043, "_DATE": 1082, "_TIME": 1083,
	"_TIMESTAMP": 1114, "_TIMESTAMPTZ": 1184, "_INTERVAL": 1186, "_TIMETZ": 1266,
	"_NUMERIC": 1700, "_UUID": 2950, "_JSONB": 3802,
	"_INET": 869, "_CIDR": 650, "_MACADDR": 829, "_MACADDR8": 774,
}

// IsPGArrayTypeName reports whether a database's own name for a column type
// means the column holds a PostgreSQL array.
//
// The driver names an array by prefixing its element type with an underscore,
// so an int[] column reports "_INT4" and a text[] column "_TEXT". Dimensionality is
// not in the name: int[] and int[][] both report "_INT4".
//
// A type the driver has no name for reports none, or under pgx its bare OID
// -- money came back as "790" -- so a name-keyed rule has to tolerate names
// that describe nothing.
func IsPGArrayTypeName(databaseTypeName string) bool {
	return strings.HasPrefix(databaseTypeName, "_") && len(databaseTypeName) > 1
}

// DecodePGArray turns a PostgreSQL array literal into a flat list.
//
// Returns ok=false when the type name is not one with a known element type or
// the literal does not parse, and the caller keeps the text it already had. A
// malformed value must stay a malformed value: returning nil would turn it
// into a missing one, which is the bug being fixed, not a smaller version of
// it.
func DecodePGArray(raw []byte, typeName string) (any, bool) {
	element, ok := arrayTypeElements[strings.ToUpper(typeName)]
	if !ok {
		return nil, false
	}
	v, err := decodePGArray(element, 0, raw)
	if err != nil {
		return nil, false
	}
	return v, true
}

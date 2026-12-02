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
	"encoding/binary"
	"errors"
	"fmt"
	"strings"

	"github.com/gsoultan/caduceus/codec"
	"github.com/gsoultan/caduceus/wire"
)

// The native PostgreSQL read path, through caduceus.
//
// caduceus decodes a column into the Go value that fits it (codec.Natural),
// which for most types is the value pgx gave and DecodePGXValue already
// normalised. Four types need a rule of their own to keep the shape a message
// had on the pgx path, measured against PostgreSQL 16 with both drivers on the
// same rows:
//
//	numeric   an exact decimal (json.Number), not its text
//	interval  the server's own text, not a time.Duration
//	inet      with its prefix length, as netip.Prefix printed it
//	arrays    element by element, flattened as pgx flattened them
//
// Where the pgx shape was a struct or a number no workflow could use -- an
// infinite date marshalled as 1, a numeric infinity as 0, bit, range and
// tsvector as pgtype structs, "char" as an int32 -- the column now carries the
// server's text instead.

// The OIDs this file has a rule for, beside those codec names.
const (
	oidNumeric  = 1700
	oidInet     = 869
	oidCIDR     = 650
	oidMacaddr  = 829
	oidMacaddr8 = 774
	oidTimetz   = 1266
)

// arrayElements maps every array type this file decodes to its element type:
// the ones codec decodes, and the ones with a rule here.
var arrayElements = map[uint32]uint32{
	1231: oidNumeric, 1041: oidInet, 651: oidCIDR, 1040: oidMacaddr, 775: oidMacaddr8, 1270: oidTimetz,
}

// elementRules are the element types decoded by DecodePGColumn's own rules;
// every other element is what codec.Natural makes of it, as pgx gave it.
var elementRules = map[uint32]bool{
	oidNumeric: true, oidInet: true, codec.Interval: true, codec.Time: true,
	codec.JSON: true, codec.JSONB: true,
}

// pgArrayElement is the element type of array type oid, if it is one this file
// decodes.
func pgArrayElement(oid uint32) (uint32, bool) {
	if element, ok := arrayElements[oid]; ok {
		return element, true
	}
	return codec.ArrayElement(oid)
}

var errBinaryInterval = errors.New("sqlutil: malformed binary interval")

// DecodePGColumn decodes one column of a row read through caduceus, given its
// type, the format it arrived in and its undecoded value, into the value the
// native read path hands to a message. nil is NULL.
func DecodePGColumn(oid uint32, format int16, raw []byte) (any, error) {
	if raw == nil {
		return nil, nil
	}
	if element, ok := pgArrayElement(oid); ok {
		return decodePGArray(element, format, raw)
	}
	switch oid {
	case oidNumeric:
		return decodeNumeric(string(raw)), nil
	case oidInet:
		return withPrefixLength(string(raw)), nil
	case codec.Interval:
		return decodeInterval(format, raw)
	case codec.Time:
		if format == 0 {
			return string(raw), nil
		}
	case codec.JSON, codec.JSONB:
		return decodeJSON(oid, format, raw), nil
	}
	v, err := codec.Natural(oid, format, raw)
	if err != nil {
		return nil, err
	}
	return DecodePGXValue(v), nil
}

// decodeJSON decodes a json or jsonb document as the generic path does
// (DecodeJSONColumn), numbers as float64. caduceus from v0.2.2 gives them as
// json.Number; messages have always carried float64, which is what
// expressions and transformers compare against. Binary jsonb is its text
// behind a version byte.
func decodeJSON(oid uint32, format int16, raw []byte) any {
	if oid == codec.JSONB && format == 1 && len(raw) > 0 && raw[0] == 1 {
		raw = raw[1:]
	}
	return DecodeJSONColumn(raw)
}

// decodePGArray decodes an array, in either format, into a flat list: a
// multidimensional array is flattened, as pgx flattened it on both read paths
// (see TestDecodeColumnFlattensAMultidimensionalArrayLikePgxDoes).
func decodePGArray(element uint32, format int16, raw []byte) (any, error) {
	array, err := codec.SplitArray(format, raw)
	if err != nil {
		return nil, err
	}
	values := make([]any, len(array.Elements))
	for i, item := range array.Elements {
		if values[i], err = decodePGElement(element, format, item); err != nil {
			return nil, err
		}
	}
	return values, nil
}

// decodePGElement decodes one array element: by this file's rule for the types
// that have one, and otherwise as codec decodes it, bytes staying bytes as
// pgx left them. An element in text of a type codec reads only in binary is
// read from its text.
func decodePGElement(oid uint32, format int16, raw []byte) (any, error) {
	if raw == nil {
		return nil, nil
	}
	if elementRules[oid] {
		return DecodePGColumn(oid, format, raw)
	}
	return codec.Natural(oid, format, raw)
}

// decodeNumeric keeps a finite numeric exact, as DecodeNumericText does on the
// generic path, and NaN and the infinities as the server spells them.
func decodeNumeric(text string) any {
	if n, ok := DecodeNumericText(text); ok {
		return n
	}
	return text
}

// withPrefixLength appends the host prefix length an inet value without one
// implies, which is how netip.Prefix printed it on the pgx path.
func withPrefixLength(text string) string {
	if strings.Contains(text, "/") {
		return text
	}
	if strings.Contains(text, ":") {
		return text + "/128"
	}
	return text + "/32"
}

// decodeInterval renders an interval in the server's text. Binary is
// microseconds, days and months, big-endian; text is already the server's.
func decodeInterval(format int16, raw []byte) (any, error) {
	if format == 0 {
		return string(raw), nil
	}
	if len(raw) != 16 {
		return nil, errBinaryInterval
	}
	micros := int64(binary.BigEndian.Uint64(raw))
	days := int32(binary.BigEndian.Uint32(raw[8:]))
	months := int32(binary.BigEndian.Uint32(raw[12:]))
	return formatIntervalParts(months, days, micros), nil
}

// DecodePGRow decodes the current row of a caduceus result, column by column,
// with DecodePGColumn.
func DecodePGRow(fields []wire.Field, raw [][]byte) ([]any, error) {
	values := make([]any, len(raw))
	for i, value := range raw {
		field := &fields[i]
		decoded, err := DecodePGColumn(field.DataTypeOID, field.Format, value)
		if err != nil {
			return nil, fmt.Errorf("column %q: %w", field.Name, err)
		}
		values[i] = decoded
	}
	return values, nil
}

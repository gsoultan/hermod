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
//	arrays    of those three and of macaddr, element by element
//
// Where the pgx shape was a struct or a number no workflow could use -- an
// infinite date marshalled as 1, a numeric infinity as 0, bit, range and
// tsvector as pgtype structs, "char" as an int32 -- the column now carries the
// server's text instead.

// The OIDs this file has a rule for, beside those codec names.
const (
	oidNumeric       = 1700
	oidInet          = 869
	oidCIDR          = 650
	oidNumericArray  = 1231
	oidInetArray     = 1041
	oidCIDRArray     = 651
	oidIntervalArray = 1187
	oidMacaddr       = 829
	oidMacaddrArray  = 1040
)

// arrayRules maps an array type this file decodes to its element type.
var arrayRules = map[uint32]uint32{
	oidNumericArray:  oidNumeric,
	oidInetArray:     oidInet,
	oidCIDRArray:     oidCIDR,
	oidIntervalArray: codec.Interval,
	oidMacaddrArray:  oidMacaddr,
}

var errBinaryInterval = errors.New("sqlutil: malformed binary interval")

// DecodePGColumn decodes one column of a row read through caduceus, given its
// type, the format it arrived in and its undecoded value, into the value the
// native read path hands to a message. nil is NULL.
func DecodePGColumn(oid uint32, format int16, raw []byte) (any, error) {
	if raw == nil {
		return nil, nil
	}
	if element, ok := arrayRules[oid]; ok {
		return decodePGArray(element, format, raw)
	}
	switch oid {
	case oidNumeric:
		return decodeNumeric(string(raw)), nil
	case oidInet:
		return withPrefixLength(string(raw)), nil
	case codec.Interval:
		return decodeInterval(format, raw)
	}
	v, err := codec.Natural(oid, format, raw)
	if err != nil {
		return nil, err
	}
	return DecodePGXValue(v), nil
}

func decodePGArray(element uint32, format int16, raw []byte) (any, error) {
	array, err := codec.SplitArray(format, raw)
	if err != nil {
		return nil, err
	}
	values := make([]any, len(array.Elements))
	for i, item := range array.Elements {
		if values[i], err = DecodePGColumn(element, format, item); err != nil {
			return nil, err
		}
	}
	return codec.Nest(values, array.Dims), nil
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

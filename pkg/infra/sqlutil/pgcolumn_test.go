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
	"encoding/json"
	"reflect"
	"testing"

	"github.com/gsoultan/caduceus/codec"
)

func intervalBinary(micros int64, days, months int32) []byte {
	b := make([]byte, 16)
	binary.BigEndian.PutUint64(b, uint64(micros))
	binary.BigEndian.PutUint32(b[8:], uint32(days))
	binary.BigEndian.PutUint32(b[12:], uint32(months))
	return b
}

// DecodePGColumn is the native read path's rule for a column read through
// caduceus. It must hand messages the shapes the pgx path handed them, measured
// against PostgreSQL 16 with both drivers side by side, except where the pgx
// shape was a struct or a number no workflow could use (noted per case).
func TestDecodePGColumn(t *testing.T) {
	const (
		numericOID      = 1700
		numericArrayOID = 1231
		inetOID         = 869
		inetArrayOID    = 1041
		cidrOID         = 650
		intervalArray   = 1187
		dateOID         = 1082
	)
	tests := []struct {
		name   string
		oid    uint32
		format int16
		raw    []byte
		want   any
	}{
		{"null", codec.Int4, 1, nil, nil},
		{"int4", codec.Int4, 1, []byte{0, 0, 0, 2}, int32(2)},
		{"text", codec.Text, 0, []byte("abc"), "abc"},
		// bytea reached messages as the raw bytes in a string; it still does.
		{"bytea", codec.Bytea, 1, []byte{0xde, 0xad}, "\xde\xad"},
		// numeric was a pgtype.Numeric that marshalled as a bare number. A
		// json.Number marshals the same and keeps every digit, and is what the
		// generic read path already produces (DecodeNumericText).
		{"numeric", numericOID, 0, []byte("12.50"), json.Number("12.50")},
		{"numeric wide", numericOID, 0, []byte("123456789012345678901234567890.123"), json.Number("123456789012345678901234567890.123")},
		{"numeric NaN", numericOID, 0, []byte("NaN"), "NaN"},
		// pgx marshalled both infinities to 0: the value now survives.
		{"numeric infinity", numericOID, 0, []byte("Infinity"), "Infinity"},
		// interval in the server's own text, as formatPGInterval renders it,
		// never a time.Duration, which would lose the day/hour distinction.
		{"interval", codec.Interval, 1, intervalBinary(7384000000, 1, 0), "1 day 02:03:04"},
		{"interval months", codec.Interval, 1, intervalBinary(0, 0, 14), "1 year 2 mons"},
		{"interval negative", codec.Interval, 1, intervalBinary(0, -3, 0), "-3 days"},
		{"interval zero", codec.Interval, 1, intervalBinary(0, 0, 0), "00:00:00"},
		{"interval text", codec.Interval, 0, []byte("1 day"), "1 day"},
		// inet kept its prefix length through netip.Prefix.
		{"inet v4", inetOID, 0, []byte("192.168.1.1"), "192.168.1.1/32"},
		{"inet v6", inetOID, 0, []byte("::1"), "::1/128"},
		{"inet with mask", inetOID, 0, []byte("10.1.2.3/8"), "10.1.2.3/8"},
		{"cidr", cidrOID, 0, []byte("10.0.0.0/8"), "10.0.0.0/8"},
		// pgx marshalled an infinite date to the number 1.
		{"date infinity", dateOID, 1, []byte{0x7f, 0xff, 0xff, 0xff}, "infinity"},
		{"numeric array", numericArrayOID, 0, []byte("{1.5,NULL,NaN}"), []any{json.Number("1.5"), nil, "NaN"}},
		{"inet array", inetArrayOID, 0, []byte("{10.0.0.1}"), []any{"10.0.0.1/32"}},
		// A multidimensional array is flattened, as pgx flattened it on both
		// read paths (TestDecodeColumnFlattensAMultidimensionalArrayLikePgxDoes).
		{"numeric 2d array", numericArrayOID, 0, []byte("{{1,2},{3,4}}"), []any{json.Number("1"), json.Number("2"), json.Number("3"), json.Number("4")}},
		{"int4 2d array", 1007, 0, []byte("{{1,2},{3,4}}"), []any{int32(1), int32(2), int32(3), int32(4)}},
		// bytea elements stay bytes, as pgx gave them.
		{"bytea array", 1001, 0, []byte(`{"\\x01"}`), []any{[]byte{1}}},
		// pgx gave each element as a net.HardwareAddr, base64 in JSON.
		{"macaddr array", 1040, 0, []byte("{08:00:2b:01:02:03}"), []any{"08:00:2b:01:02:03"}},
		{"empty numeric array", numericArrayOID, 0, []byte("{}"), []any{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := DecodePGColumn(tt.oid, tt.format, tt.raw)
			if err != nil {
				t.Fatalf("DecodePGColumn: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("DecodePGColumn = %#v (%T), want %#v (%T)", got, got, tt.want, tt.want)
			}
		})
	}
}

// interval[] is a binary array; each element is rendered like a lone interval.
func TestDecodePGColumnIntervalArray(t *testing.T) {
	element := intervalBinary(0, 1, 0)
	raw := []byte{
		0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0x04, 0xa2, // one dim, no nulls, interval
		0, 0, 0, 1, 0, 0, 0, 1, // one element, lower bound 1
		0, 0, 0, 16,
	}
	raw = append(raw, element...)
	got, err := DecodePGColumn(1187, 1, raw)
	if err != nil {
		t.Fatalf("DecodePGColumn: %v", err)
	}
	if want := []any{"1 day"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("DecodePGColumn = %#v, want %#v", got, want)
	}
}

// A malformed value is an error, not a panic or a silent nil.
func TestDecodePGColumnRefusesMalformed(t *testing.T) {
	if _, err := DecodePGColumn(1231, 0, []byte("{1.5")); err == nil {
		t.Error("accepted a malformed numeric array")
	}
	if _, err := DecodePGColumn(codec.Interval, 1, []byte{1, 2}); err == nil {
		t.Error("accepted a truncated interval")
	}
}

// caduceus v0.2.2 decodes json and jsonb numbers as json.Number. Messages have
// always carried them as float64, as pgx gave them and as the generic path
// (DecodeJSONColumn) still does, and expressions and transformers compare
// against that. The native path keeps the shape the pipeline was built on, in
// both formats and inside arrays.
func TestDecodePGColumnKeepsJSONNumbersAsFloat64(t *testing.T) {
	want := map[string]any{"n": 1.5, "list": []any{float64(2)}}
	for _, tc := range []struct {
		name   string
		oid    uint32
		format int16
		raw    []byte
	}{
		{"json text", codec.JSON, 0, []byte(`{"n":1.5,"list":[2]}`)},
		{"jsonb text", codec.JSONB, 0, []byte(`{"n": 1.5, "list": [2]}`)},
		{"jsonb binary", codec.JSONB, 1, append([]byte{1}, `{"n": 1.5, "list": [2]}`...)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := DecodePGColumn(tc.oid, tc.format, tc.raw)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("DecodePGColumn = %#v, want %#v", got, want)
			}
		})
	}
	got, err := DecodePGColumn(3807, 0, []byte(`{"{\"n\": 1}"}`)) // jsonb[]
	if err != nil {
		t.Fatal(err)
	}
	if want := []any{map[string]any{"n": float64(1)}}; !reflect.DeepEqual(got, want) {
		t.Errorf("jsonb[] = %#v, want %#v", got, want)
	}
}

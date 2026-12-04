// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package chdriver

import (
	"reflect"
	"testing"
	"time"
)

func TestNormalize(t *testing.T) {
	tests := map[string]string{
		"clickhouse://u:p@a:9000,b:9000/db?compress=lz4":                "clickhouse://u:p@a:9000/db?compress=lz4",
		"clickhouse://a:9000/db?compress_level=3&max_execution_time=60": "clickhouse://a:9000/db?max_execution_time=60",
		"tcp://a:9000?database=db":                                      "tcp://a:9000?database=db",
	}
	for in, want := range tests {
		if got := Normalize(in); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
	cfg, err := ParseConfig("clickhouse://u:p@a:9001,b:9000/db")
	if err != nil || cfg.Host != "a" || cfg.Port != 9001 || cfg.Database != "db" || cfg.User != "u" {
		t.Errorf("config %+v %v", cfg, err)
	}
}

func TestTrimDecimal(t *testing.T) {
	for in, want := range map[string]string{"123.450": "123.45", "100.00": "100", "-0.500": "-0.5", "42": "42", "0.000": "0"} {
		if got := TrimDecimal(in); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

// These are what clickhouse-go wrote for the same values, measured against
// ClickHouse 24.8; caduceus refuses each as it stands.
func TestCoerceAsClickHouseGo(t *testing.T) {
	tests := []struct {
		v    any
		typ  string
		want any
	}{
		{float64(3.5), "Int64", int64(3)},
		{float64(3), "Nullable(UInt32)", uint64(3)},
		{float64(-2.9), "Int8", int64(-2)},
		{float64(2.5), "Float64", float64(2.5)},
		{nil, "Int64", int64(0)},
		{nil, "Nullable(Int64)", nil},
		{nil, "LowCardinality(String)", ""},
		{nil, "LowCardinality(Nullable(String))", nil},
		{nil, "DateTime64(3)", epoch},
		{nil, "UUID", "00000000-0000-0000-0000-000000000000"},
		{nil, "Array(String)", []any{}},
		{nil, "Bool", false},
		{[]any{float64(1), nil}, "Array(Nullable(Int64))", []any{int64(1), nil}},
		{int64(5), "DateTime64(3)", time.Unix(0, 5e6).UTC()},
		{int64(5), "Int64", int64(5)},
		{"7", "Int64", "7"},
	}
	for _, tt := range tests {
		if got := Coerce(tt.v, tt.typ); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%T(%v) into %s: %T(%v), want %T(%v)", tt.v, tt.v, tt.typ, got, got, tt.want, tt.want)
		}
	}
}

func TestValueAsClickHouseGo(t *testing.T) {
	tests := []struct {
		typ  string
		in   any
		want any
	}{
		{"Decimal(18, 3)", "123.450", "123.45"},
		{"Nullable(Decimal(9, 2))", "1.50", "1.5"},
		{"Nullable(Decimal(9, 2))", nil, nil},
		{"String", []byte("x"), "x"},
		{"UInt64", uint64(7), uint64(7)},
	}
	for _, tt := range tests {
		if got := Value(tt.typ, tt.in); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s %v: %#v, want %#v", tt.typ, tt.in, got, tt.want)
		}
	}
}

func TestAddrConfig(t *testing.T) {
	tests := map[string][2]any{
		"ch:9001":  {"ch", 9001},
		"ch":       {"ch", 0},
		"":         {"localhost", 9000},
		"[::1]:91": {"::1", 91},
	}
	for addr, want := range tests {
		cfg := addrConfig(addr, "db")
		if cfg.Host != want[0] || cfg.Port != want[1] || cfg.Database != "db" {
			t.Errorf("%q: %+v, want %v", addr, cfg, want)
		}
	}
}

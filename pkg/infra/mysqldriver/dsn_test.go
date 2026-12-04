// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package mysqldriver

import (
	"net/url"
	"testing"
	"time"
)

func TestNormalize(t *testing.T) {
	tests := []struct {
		name, dsn string
		want      url.Values
		parseTime bool
	}{
		{
			// What BuildConnectionString writes for every stored connector.
			name: "go-sql-driver defaults are made explicit",
			dsn:  "app:p%40ss@tcp(db:3306)/shop",
			want: url.Values{"tls": {"false"}, "allowPublicKeyRetrieval": {"true"}, "statementCacheCapacity": {"-1"}},
		},
		{
			name: "what the string says is kept",
			dsn:  "app:pw@tcp(db:3306)/shop?tls=skip-verify&statementCacheCapacity=32&allowPublicKeyRetrieval=false&loc=Asia%2FJakarta",
			want: url.Values{"tls": {"skip-verify"}, "allowPublicKeyRetrieval": {"false"}, "statementCacheCapacity": {"32"}, "loc": {"Asia/Jakarta"}},
		},
		{
			// caduceus would send these as session variables, and the
			// server refuses an unknown one with error 1193.
			name:      "go-sql-driver-only parameters are dropped",
			dsn:       "app:pw@tcp(db:3306)/shop?parseTime=true&compress=true&timeTruncate=1s&serverPubKey=k&sql_mode=ANSI",
			want:      url.Values{"tls": {"false"}, "allowPublicKeyRetrieval": {"true"}, "statementCacheCapacity": {"-1"}, "sql_mode": {"ANSI"}},
			parseTime: true,
		},
		{
			name: "a '?' in the password is not the parameters",
			dsn:  "app:p?w@tcp(db:3306)/shop",
			want: url.Values{"tls": {"false"}, "allowPublicKeyRetrieval": {"true"}, "statementCacheCapacity": {"-1"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, opts := Normalize(tt.dsn)
			head, query := splitQuery(got)
			wantHead, _ := splitQuery(tt.dsn)
			if head != wantHead {
				t.Errorf("head %q, want %q", head, wantHead)
			}
			values, err := url.ParseQuery(query)
			if err != nil {
				t.Fatal(err)
			}
			if values.Encode() != tt.want.Encode() {
				t.Errorf("params %s, want %s", values.Encode(), tt.want.Encode())
			}
			if opts.ParseTime != tt.parseTime {
				t.Errorf("parseTime %v", opts.ParseTime)
			}
		})
	}
}

func TestParseConfigReadsTheNormalizedString(t *testing.T) {
	cfg, err := ParseConfig("app:pw@tcp(db:3307)/shop?parseTime=true")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Address != "db:3307" || cfg.User != "app" || cfg.Password != "pw" || cfg.Database != "shop" {
		t.Errorf("config %+v", cfg)
	}
	if _, ok := cfg.Params["parseTime"]; ok {
		t.Error("parseTime would be sent as a session variable")
	}
}

// formatTime must write exactly what go-sql-driver wrote; these are its
// outputs for the same times.
func TestFormatTimeAsGoSQLDriver(t *testing.T) {
	jakarta := time.FixedZone("WIB", 7*3600)
	tests := []struct {
		in   time.Time
		want string
	}{
		{time.Time{}, "0000-00-00"},
		{time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC), "2024-01-02"},
		{time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC), "2024-01-02 03:04:05"},
		{time.Date(2024, 1, 2, 3, 4, 5, 123456000, time.UTC), "2024-01-02 03:04:05.123456"},
		{time.Date(2024, 1, 2, 3, 4, 5, 120000000, time.UTC), "2024-01-02 03:04:05.12"},
		{time.Date(2024, 1, 2, 10, 4, 5, 0, jakarta), "2024-01-02 03:04:05"},
	}
	for _, tt := range tests {
		got, ok := bindTime(tt.in, time.UTC)
		if !ok || got != tt.want {
			t.Errorf("%v: %v %v, want %q", tt.in, got, ok, tt.want)
		}
	}
	if _, ok := bindTime("x", time.UTC); ok {
		t.Error("a string was rewritten")
	}
}

// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package pgxutil

import "testing"

// An SSL Mode of "disabled" used to fail every connection with
//
//	caduceus/wire: invalid connection string: sslmode "disabled" is not one of
//	disable, allow, prefer, require, verify-ca, verify-full
//
// The SSL Mode setting is free text, often a secret, so a user who meant "no
// TLS" could store "disabled", "off" or "false", and pgx refused those the same
// way. Hermod now reads the spellings people actually type as the libpq mode
// they mean, so a stored connector with one of them connects.
func TestParseWireConfigAcceptsCommonSSLModeSpellings(t *testing.T) {
	tests := []struct {
		name    string
		conn    string
		wantTLS bool
	}{
		{"url disabled", "postgres://u:p@db.example.com:5432/app?sslmode=disabled", false},
		{"url upper case", "postgres://u:p@db.example.com:5432/app?sslmode=DISABLE", false},
		{"url off", "postgres://u:p@db.example.com:5432/app?sslmode=off", false},
		{"url false", "postgres://u:p@db.example.com:5432/app?sslmode=false", false},
		{"url required", "postgres://u:p@db.example.com:5432/app?sslmode=required", true},
		{"dsn disabled", "host=db.example.com port=5432 user=u password=p dbname=app sslmode=disabled", false},
		{"dsn quoted", "host=db.example.com user=u dbname=app sslmode='Disabled'", false},
		{"dsn spaced", "host=db.example.com user=u dbname=app sslmode = disabled", false},
		{"dsn required", "host=db.example.com user=u dbname=app sslmode=required", true},
		{"canonical stays", "postgres://u:p@db.example.com:5432/app?sslmode=disable", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, _, err := ParseWireConfig(tt.conn, ApplicationName)
			if err != nil {
				t.Fatalf("ParseWireConfig(%q): %v", tt.conn, err)
			}
			if got := cfg.TLSConfig != nil; got != tt.wantTLS {
				t.Fatalf("TLS = %v, want %v", got, tt.wantTLS)
			}
			if !tt.wantTLS && len(cfg.Fallbacks) != 0 {
				t.Fatalf("a disabled mode must not fall back to another mode, got %d fallbacks", len(cfg.Fallbacks))
			}

			pool, _, err := ParsePoolConfig(tt.conn)
			if err != nil {
				t.Fatalf("ParsePoolConfig(%q): %v", tt.conn, err)
			}
			if got := pool.ConnConfig.TLSConfig != nil; got != tt.wantTLS {
				t.Fatalf("pool TLS = %v, want %v", got, tt.wantTLS)
			}
		})
	}
}

// A mode nobody could mean must still be refused, not silently read as
// "disable": quietly dropping TLS a user asked for would be worse than the error.
func TestParseWireConfigStillRefusesUnknownSSLMode(t *testing.T) {
	for _, conn := range []string{
		"postgres://u:p@db.example.com/app?sslmode=maybe",
		"host=db.example.com dbname=app sslmode=maybe",
	} {
		if _, _, err := ParseWireConfig(conn, ApplicationName); err == nil {
			t.Fatalf("ParseWireConfig(%q) accepted an unknown sslmode", conn)
		}
	}
}

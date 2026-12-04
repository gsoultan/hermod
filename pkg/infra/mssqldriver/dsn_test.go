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
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gsoultan/caduceus/mssql"
)

func TestNormalize(t *testing.T) {
	tests := []struct {
		name, dsn string
		check     func(t *testing.T, cfg *mssql.Config)
	}{
		{
			// What BuildConnectionString writes for every stored connector:
			// no encrypt, which go-mssqldb read as "trust the certificate".
			name: "no encrypt trusts the certificate, as go-mssqldb did",
			dsn:  "sqlserver://sa:p%40ss@db:1433?database=shop",
			check: func(t *testing.T, cfg *mssql.Config) {
				if !cfg.TrustServerCertificate || cfg.Encrypt != mssql.EncryptLogin {
					t.Errorf("trust %v encrypt %v", cfg.TrustServerCertificate, cfg.Encrypt)
				}
				if cfg.Password != "p@ss" || cfg.Database != "shop" || cfg.Port != 1433 {
					t.Errorf("config %+v", cfg)
				}
			},
		},
		{
			name: "an explicit encrypt keeps verifying",
			dsn:  "sqlserver://sa:pw@db:1433?database=shop&encrypt=true",
			check: func(t *testing.T, cfg *mssql.Config) {
				if cfg.TrustServerCertificate || cfg.Encrypt != mssql.EncryptOn {
					t.Errorf("trust %v encrypt %v", cfg.TrustServerCertificate, cfg.Encrypt)
				}
			},
		},
		{
			name: "strict becomes true; unknown settings are dropped",
			dsn:  "sqlserver://sa:pw@db:1433?database=shop&encrypt=strict&certificate=/ca.pem&ApplicationIntent=ReadOnly&TrustServerCertificate=false",
			check: func(t *testing.T, cfg *mssql.Config) {
				if cfg.TrustServerCertificate || cfg.Encrypt != mssql.EncryptOn {
					t.Errorf("trust %v encrypt %v", cfg.TrustServerCertificate, cfg.Encrypt)
				}
			},
		},
		{
			name: "ADO form",
			dsn:  "server=db,1433;user id=sa;password=pw;database=shop;failoverpartner=db2",
			check: func(t *testing.T, cfg *mssql.Config) {
				if !cfg.TrustServerCertificate || cfg.Host != "db" || cfg.User != "sa" {
					t.Errorf("config %+v", cfg)
				}
			},
		},
		{
			name: "ODBC prefix",
			dsn:  "odbc:server=db;user id=sa;password=pw;encrypt=disable",
			check: func(t *testing.T, cfg *mssql.Config) {
				if cfg.Encrypt != mssql.EncryptOff {
					t.Errorf("encrypt %v", cfg.Encrypt)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := mssql.ParseConfig(Normalize(tt.dsn))
			if err != nil {
				t.Fatalf("caduceus refused the normalized string: %v", err)
			}
			tt.check(t, cfg)
		})
	}
}

func TestNormalizeKeepsThePasswordOutOfReach(t *testing.T) {
	got := Normalize("sqlserver://sa:a%26b%3Dc@db?database=x")
	u, err := url.Parse(got)
	if err != nil {
		t.Fatal(err)
	}
	if pw, _ := u.User.Password(); pw != "a&b=c" || strings.Contains(u.RawQuery, "a&b") {
		t.Errorf("password %q in %q", pw, got)
	}
}

// go-mssqldb sent every time.Time as datetimeoffset with the value's own
// offset. caduceus sends a plain time.Time as datetime2 in UTC, which stored
// 03:04:05+07:00 as 20:04:05 in a datetime column and as +00:00 in a
// datetimeoffset one; binding it as mssql.DateTimeOffset stores both as before.
func TestBindTimeSendsADateTimeOffset(t *testing.T) {
	for _, in := range []time.Time{
		time.Date(2024, 1, 2, 3, 4, 5, 6, time.FixedZone("", 7*3600)),
		time.Date(2024, 1, 2, 3, 4, 5, 6, time.UTC),
	} {
		got, ok := bindTime(in)
		dto, isDTO := got.(mssql.DateTimeOffset)
		if !ok || !isDTO || !time.Time(dto).Equal(in) {
			t.Errorf("%v: got %#v %v", in, got, ok)
			continue
		}
		if _, off := time.Time(dto).Zone(); func() int { _, o := in.Zone(); return o }() != off {
			t.Errorf("%v: offset %d lost", in, off)
		}
	}
	if _, ok := bindTime("x"); ok {
		t.Error("a string was rewritten")
	}
}

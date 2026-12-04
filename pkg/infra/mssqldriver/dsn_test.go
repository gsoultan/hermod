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

func TestBindTimeKeepsTheWallTime(t *testing.T) {
	in := time.Date(2024, 1, 2, 3, 4, 5, 6, time.FixedZone("", 7*3600))
	got, ok := bindTime(in)
	want := time.Date(2024, 1, 2, 3, 4, 5, 6, time.UTC)
	if !ok || !got.(time.Time).Equal(want) {
		t.Errorf("got %v %v", got, ok)
	}
	if _, ok := bindTime(want); ok {
		t.Error("a UTC time was rewritten")
	}
}

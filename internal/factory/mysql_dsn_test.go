// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package factory

import (
	"testing"

	"github.com/gsoultan/hermod/pkg/infra/mysqldriver"
)

// The MySQL and MariaDB connection string used to pass the user and password
// through url.QueryEscape. The MySQL driver does not unescape them, so a
// password like "p@ss!w0rd" reached the server as "p%40ss%21w0rd" and every
// connection was refused with "Access denied", for any password holding one of
// the characters QueryEscape rewrites (! # $ & + , / : ; = ? @ [ ] space %).
func TestBuildConnectionStringMySQLKeepsTheCredentialsAsTyped(t *testing.T) {
	cases := []struct{ user, password string }{
		{"app", "p@ss!w0rd"},
		{"app", "a b+c&d=e?f#g$h%i/j:k;l,m[n]"},
		{"report_user", "plain"},
		{"app", ""},
	}
	for _, kind := range []string{"mysql", "mariadb"} {
		for _, c := range cases {
			dsn := BuildConnectionString(map[string]string{
				"host": "db.internal", "port": "3306", "user": c.user,
				"password": c.password, "dbname": "sales",
			}, kind)
			cfg, err := mysqldriver.ParseConfig(dsn)
			if err != nil {
				t.Fatalf("%s %q: the DSN %q does not parse: %v", kind, c.password, dsn, err)
			}
			if cfg.User != c.user || cfg.Password != c.password {
				t.Errorf("%s: user/password = %q/%q, want %q/%q", kind, cfg.User, cfg.Password, c.user, c.password)
			}
			if cfg.Address != "db.internal:3306" || cfg.Database != "sales" || cfg.Network != "tcp" {
				t.Errorf("%s: addr/db/net = %q/%q/%q", kind, cfg.Address, cfg.Database, cfg.Network)
			}
		}
	}
}

// The DSN is the one go-sql-driver's FormatDSN wrote for these fields, which
// stored connections were built with before the driver was replaced.
func TestMySQLDSNIsTheFormGoSQLDriverWrote(t *testing.T) {
	cases := map[string]string{
		mysqlDSN("db.internal", "3306", "app", "p@ss!w0rd", "sales"): "app:p@ss!w0rd@tcp(db.internal:3306)/sales",
		mysqlDSN("db.internal", "3306", "app", "", "sales"):          "app@tcp(db.internal:3306)/sales",
		mysqlDSN("::1", "3306", "app", "x", "my db"):                 "app:x@tcp([::1]:3306)/my%20db",
		mysqlDSN("db", "3306", "", "", ""):                           "tcp(db:3306)/",
		mysqlDSN("db", "3306", "", "x", ""):                          "tcp(db:3306)/",
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

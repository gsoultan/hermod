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

import (
	"testing"

	"github.com/gsoultan/caduceus/wire"
)

// The replication connection moved from pgx to caduceus, which reads the same
// connection strings. Hermod's own keys must still be stripped first: a server
// refuses a startup parameter it does not know, so a CDC source configured
// with pgbouncer=true or pool_lookup_reserve would never connect.
func TestParseWireConfigStripsHermodKeys(t *testing.T) {
	for _, tc := range []struct {
		name, dsn  string
		wantPooled bool
	}{
		{"url", "postgres://u:p@db:5433/app?pgbouncer=true&pool_lookup_reserve=2&sslmode=disable", true},
		{"keywords", "host=db port=5433 user=u password=p dbname=app pool_mode=transaction sslmode=disable", true},
		{"plain", "postgres://u:p@db:5433/app?sslmode=disable", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, pooled, err := ParseWireConfig(tc.dsn, "hermod-test")
			if err != nil {
				t.Fatalf("ParseWireConfig: %v", err)
			}
			if pooled != tc.wantPooled {
				t.Errorf("pooled = %v, want %v", pooled, tc.wantPooled)
			}
			if cfg.Host != "db" || cfg.Port != 5433 || cfg.User != "u" || cfg.Database != "app" {
				t.Errorf("got host=%s port=%d user=%s db=%s", cfg.Host, cfg.Port, cfg.User, cfg.Database)
			}
			for _, key := range []string{"pgbouncer", "pool_mode", ParamLookupReserve} {
				if _, sent := cfg.RuntimeParams[key]; sent {
					t.Errorf("%s would be sent to the server as a startup parameter", key)
				}
			}
			if got := cfg.RuntimeParams["application_name"]; got != "hermod-test" {
				t.Errorf("application_name = %q, want hermod-test", got)
			}
		})
	}
}

// A name the DSN gives is the operator's, and wins.
func TestParseWireConfigKeepsTheDSNsApplicationName(t *testing.T) {
	cfg, _, err := ParseWireConfig("postgres://u@db/app?application_name=mine&sslmode=disable", "hermod")
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.RuntimeParams["application_name"]; got != "mine" {
		t.Errorf("application_name = %q, want mine", got)
	}
}

// Errors are classified by SQLSTATE through the SQLState method, which any
// driver's server error can carry.
func TestSQLState(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"caduceus", &wire.Error{Code: "55006"}, "55006"},
		{"caduceus wrapped in a connect error", &wire.ConnectError{Err: &wire.Error{Code: "28P01"}}, "28P01"},
		{"another driver's error", sqlStateErr("42601"), "42601"},
		{"neither", errBoom{}, ""},
		{"nil", nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := SQLState(tc.err); got != tc.want {
				t.Errorf("SQLState = %q, want %q", got, tc.want)
			}
		})
	}
}

type sqlStateErr string

func (e sqlStateErr) Error() string    { return "server error " + string(e) }
func (e sqlStateErr) SQLState() string { return string(e) }

type errBoom struct{}

func (errBoom) Error() string { return "boom" }

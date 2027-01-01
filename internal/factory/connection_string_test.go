// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package factory_test

import (
	"strings"
	"testing"

	"github.com/gsoultan/hermod/internal/factory"
)

func TestBuildConnectionString_RabbitMQ_SSL(t *testing.T) {
	tests := []struct {
		name       string
		cfg        map[string]string
		sourceType string
		expected   string
	}{
		{
			name: "RabbitMQ Queue No SSL Default Port",
			cfg: map[string]string{
				"host": "localhost",
			},
			sourceType: "rabbitmq_queue",
			expected:   "amqp://localhost:5672/",
		},
		{
			name: "RabbitMQ Queue SSL Default Port",
			cfg: map[string]string{
				"host":    "localhost",
				"use_ssl": "true",
			},
			sourceType: "rabbitmq_queue",
			expected:   "amqps://localhost:5671/",
		},
		{
			name: "RabbitMQ Stream No SSL Default Port",
			cfg: map[string]string{
				"host": "localhost",
			},
			sourceType: "rabbitmq",
			expected:   "rabbitmq-stream://localhost:5552/",
		},
		{
			name: "RabbitMQ Stream SSL Default Port",
			cfg: map[string]string{
				"host":    "localhost",
				"use_ssl": "true",
			},
			sourceType: "rabbitmq",
			expected:   "rabbitmq-streams://localhost:5551/",
		},
		{
			name: "RabbitMQ Queue SSL Custom Port",
			cfg: map[string]string{
				"host":    "localhost",
				"port":    "1234",
				"use_ssl": "true",
			},
			sourceType: "rabbitmq_queue",
			expected:   "amqps://localhost:1234/",
		},
		{
			name: "RabbitMQ Queue with Credentials and VHost",
			cfg: map[string]string{
				"host":     "localhost",
				"user":     "user",
				"password": "pass",
				"dbname":   "vhost",
				"use_ssl":  "true",
			},
			sourceType: "rabbitmq_queue",
			expected:   "amqps://user:pass@localhost:5671/vhost",
		},
		{
			name: "Postgres PgBouncer Auto-detection",
			cfg: map[string]string{
				"host": "localhost",
				"port": "6432",
			},
			sourceType: "postgres",
			expected:   "postgres://localhost:6432/?pgbouncer=true&sslmode=disable",
		},
		{
			name: "Postgres Explicit PgBouncer override",
			cfg: map[string]string{
				"host":      "localhost",
				"port":      "6432",
				"pgbouncer": "false",
			},
			sourceType: "postgres",
			expected:   "postgres://localhost:6432/?pgbouncer=false&sslmode=disable",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := factory.BuildConnectionString(tt.cfg, tt.sourceType)
			if got != tt.expected {
				t.Errorf("BuildConnectionString() = %v, want %v", got, tt.expected)
			}
		})
	}
}

// The SQLite sink form wrote its file under db_path while the connection read
// path, so a sink saved from it opened no file. The form now writes path;
// sinks already saved with db_path must keep opening the file they name.
func TestBuildConnectionStringSQLiteReadsPathAndTheOlderDBPath(t *testing.T) {
	cases := []struct {
		name string
		cfg  map[string]string
		want string
	}{
		{"path", map[string]string{"path": "/data/a.db"}, "/data/a.db"},
		{"saved before the fix", map[string]string{"db_path": "/data/old.db"}, "/data/old.db"},
		{"both: path wins", map[string]string{"path": "/data/a.db", "db_path": "/data/old.db"}, "/data/a.db"},
		{"connection string", map[string]string{"connection_string": "/data/cs.db", "db_path": "/data/old.db"}, "/data/cs.db"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := factory.BuildConnectionString(tc.cfg, "sqlite"); got != tc.want {
				t.Errorf("BuildConnectionString = %q, want %q", got, tc.want)
			}
		})
	}
}

// The pool every workflow on one source database shares was sized only by
// pool_max_conns inside a hand-written connection URI, which the form had no
// field for: the form's host and port fields always got Hermod's default of
// 50 per worker, however many workflows shared the source. The form's Max
// connections field now reaches the pool.
func TestBuildConnectionStringCarriesThePostgresPoolSize(t *testing.T) {
	cases := []struct {
		name string
		cfg  map[string]string
		want string
	}{
		{"set", map[string]string{"host": "db", "port": "5432", "pool_max_conns": "200"},
			"postgres://db:5432/?pool_max_conns=200&sslmode=disable"},
		{"blank keeps the default", map[string]string{"host": "db", "port": "5432", "pool_max_conns": " "},
			"postgres://db:5432/?sslmode=disable"},
		{"not a positive number is ignored", map[string]string{"host": "db", "port": "5432", "pool_max_conns": "0"},
			"postgres://db:5432/?sslmode=disable"},
		{"garbage is ignored", map[string]string{"host": "db", "port": "5432", "pool_max_conns": "lots"},
			"postgres://db:5432/?sslmode=disable"},
		{"how long connections are kept", map[string]string{"host": "db", "port": "5432", "pool_max_conn_idle_time": "20s", "pool_max_conn_lifetime": " 10m "},
			"postgres://db:5432/?pool_max_conn_idle_time=20s&pool_max_conn_lifetime=10m0s&sslmode=disable"},
		{"not a positive duration is ignored", map[string]string{"host": "db", "port": "5432", "pool_max_conn_idle_time": "soon", "pool_max_conn_lifetime": "0s"},
			"postgres://db:5432/?sslmode=disable"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := factory.BuildConnectionString(tc.cfg, "postgres"); got != tc.want {
				t.Errorf("BuildConnectionString = %q, want %q", got, tc.want)
			}
		})
	}
}

// The SSL Mode setting is free text, often a secret, and one holding "disabled" (or
// "off", "false", any case) built "sslmode=disabled", which the driver refuses:
// sampling, Test Connection and the workflow itself all failed. The built
// string now carries the mode the user meant.
func TestBuildConnectionString_PostgresSSLModeAliases(t *testing.T) {
	for _, tc := range []struct{ value, want string }{
		{"", "disable"},
		{"disabled", "disable"},
		{"Disable", "disable"},
		{"off", "disable"},
		{"required", "require"},
		// A {{secret.NAME}} resolves before the string is built, and a secret
		// saved from a file or a shell often ends with a newline.
		{"disable\n", "disable"},
		{" disabled ", "disable"},
		{"verify-full", "verify-full"},
	} {
		value, want := tc.value, tc.want
		got := factory.BuildConnectionString(map[string]string{
			"host": "db", "port": "5432", "user": "u", "dbname": "app", "sslmode": value,
		}, "postgres")
		if !strings.Contains(got, "sslmode="+want) {
			t.Errorf("sslmode %q built %q, want sslmode=%s", value, got, want)
		}
	}
}

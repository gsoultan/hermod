// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package sql

import (
	"strings"
	"testing"
)

// Hermod could not use MySQL or MariaDB as its platform database at all: Init
// sent the shared DDL unchanged, and the first table, sources, was refused
// with error 1170, "BLOB/TEXT column 'id' used in key specification without a
// key length". Past that, "schemas" and "schema" are reserved words there and
// "key" is one too, a TEXT column cannot have a DEFAULT, and MySQL has no
// CREATE INDEX IF NOT EXISTS. These pin the rewrite that makes each statement
// acceptable; mysql_platform_integration_test.go runs it on real servers.
func TestMySQLDDLRewritesTheSharedSchema(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "a TEXT key becomes VARCHAR, the rest LONGTEXT, and times DATETIME(6)",
			in:   "CREATE TABLE IF NOT EXISTS sources (\n id TEXT PRIMARY KEY,\n name TEXT NOT NULL UNIQUE,\n config TEXT,\n active BOOLEAN DEFAULT FALSE,\n created_at TIMESTAMP\n)",
			want: "CREATE TABLE IF NOT EXISTS sources (id VARCHAR(255) PRIMARY KEY, name VARCHAR(255) NOT NULL UNIQUE, config LONGTEXT, active BOOLEAN DEFAULT FALSE, created_at DATETIME(6))" + mysqlTableSuffix,
		},
		{
			name: "columns of a table-level key become VARCHAR",
			in:   "CREATE TABLE IF NOT EXISTS workflow_node_states (workflow_id TEXT, node_id TEXT, state TEXT, PRIMARY KEY (workflow_id, node_id))",
			want: "CREATE TABLE IF NOT EXISTS workflow_node_states (workflow_id VARCHAR(255), node_id VARCHAR(255), state LONGTEXT, PRIMARY KEY (workflow_id, node_id))" + mysqlTableSuffix,
		},
		{
			name: "a TEXT column with a default becomes VARCHAR, a BLOB LONGBLOB",
			in:   "CREATE TABLE IF NOT EXISTS outbox (id TEXT PRIMARY KEY, payload BLOB, status TEXT DEFAULT 'pending', ts TIMESTAMP DEFAULT CURRENT_TIMESTAMP)",
			want: "CREATE TABLE IF NOT EXISTS outbox (id VARCHAR(255) PRIMARY KEY, payload LONGBLOB, status VARCHAR(255) DEFAULT 'pending', ts DATETIME(6) DEFAULT CURRENT_TIMESTAMP(6))" + mysqlTableSuffix,
		},
		{
			name: "an added column gets the same types",
			in:   "ALTER TABLE ml_jobs ADD COLUMN status TEXT NOT NULL DEFAULT 'queued'",
			want: "ALTER TABLE ml_jobs ADD COLUMN status VARCHAR(255) NOT NULL DEFAULT 'queued'",
		},
		{
			name: "an index drops IF NOT EXISTS and prefixes LONGTEXT columns",
			in:   "CREATE INDEX IF NOT EXISTS idx_dead_letters_group ON dead_letters(workflow_id, record_key, status)",
			want: "CREATE INDEX idx_dead_letters_group ON dead_letters(workflow_id(255), record_key(255), status)",
		},
		{
			name: "an index keeps DESC and leaves key columns whole",
			in:   "CREATE INDEX IF NOT EXISTS idx_workflows_created_at ON workflows(created_at DESC, id DESC)",
			want: "CREATE INDEX idx_workflows_created_at ON workflows(created_at DESC, id DESC)",
		},
		{
			name: "anything else is untouched",
			in:   "SELECT id FROM sources WHERE id = ?",
			want: "SELECT id FROM sources WHERE id = ?",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := mysqlDDL(tt.in); got != tt.want {
				t.Errorf("mysqlDDL:\n got %s\nwant %s", got, tt.want)
			}
		})
	}
}

func TestMySQLQuoteReservedQuotesOnlyIdentifiers(t *testing.T) {
	tests := []struct{ in, want string }{
		{"SELECT value FROM settings WHERE key = ?", "SELECT value FROM settings WHERE `key` = ?"},
		{"SELECT id FROM schemas WHERE name = ?", "SELECT id FROM `schemas` WHERE name = ?"},
		{"UPDATE workflows SET schema_type = ?, schema = ?", "UPDATE workflows SET schema_type = ?, `schema` = ?"},
		// Keywords are upper case in Hermod's SQL and stay as they are.
		{"CREATE TABLE t (id VARCHAR(255) PRIMARY KEY)", "CREATE TABLE t (id VARCHAR(255) PRIMARY KEY)"},
		{"INSERT INTO settings (`key`, value) VALUES (?, ?) ON DUPLICATE KEY UPDATE value = VALUES(value)",
			"INSERT INTO settings (`key`, value) VALUES (?, ?) ON DUPLICATE KEY UPDATE value = VALUES(value)"},
		// Text in a literal is data, not a name.
		{"SELECT 'key', 'it''s schema' FROM t", "SELECT 'key', 'it''s schema' FROM t"},
		{"SELECT table_name FROM information_schema.tables", "SELECT table_name FROM information_schema.tables"},
	}
	for _, tt := range tests {
		if got := mysqlQuoteReserved(tt.in); got != tt.want {
			t.Errorf("mysqlQuoteReserved(%q)\n got %q\nwant %q", tt.in, got, tt.want)
		}
	}
}

// Every table Init creates must come out with no TEXT or BLOB key, no default
// on a TEXT column and no TIMESTAMP: a table added later in the shared DDL is
// covered without a test of its own.
func TestMySQLDDLLeavesNoTypeMySQLRefuses(t *testing.T) {
	s := &sqlStorage{driver: "mysql", queries: newQueryRegistry("mysql")}
	for key, query := range commonQueries {
		if _, _, ok := parseCreateTable(query); !ok {
			continue
		}
		got := s.prepareQuery(query)
		for _, def := range splitColumnDefs(got[strings.Index(got, "(")+1 : strings.LastIndex(got, ")")]) {
			upper := strings.ToUpper(def)
			fields := strings.Fields(upper)
			if len(fields) < 2 {
				continue
			}
			typ := fields[1]
			keyed := strings.Contains(upper, "PRIMARY KEY") || strings.Contains(upper, "UNIQUE")
			if (typ == "LONGTEXT" || typ == "LONGBLOB") && (keyed || strings.Contains(upper, " DEFAULT ")) {
				t.Errorf("%s: %q is a key or has a default, which MySQL refuses on %s", key, def, typ)
			}
			if typ == "TEXT" || typ == "BLOB" || typ == "TIMESTAMP" {
				t.Errorf("%s: %q still has the portable type %s", key, def, typ)
			}
		}
	}
}

func TestPlatformDSNTurnsParseTimeOnForMySQL(t *testing.T) {
	const mode = "sql_mode=%27STRICT_TRANS_TABLES%2CERROR_FOR_DIVISION_BY_ZERO%2CNO_ENGINE_SUBSTITUTION%27"
	tests := []struct{ driver, in, want string }{
		{"mysql", "user:pass@tcp(localhost:3306)/hermod", "user:pass@tcp(localhost:3306)/hermod?parseTime=true&" + mode},
		{"mysql", "user:pass@tcp(localhost:3306)/hermod?parseTime=false&loc=UTC", "user:pass@tcp(localhost:3306)/hermod?loc=UTC&parseTime=true&" + mode},
		// An operator's own sql_mode is kept.
		{"mysql", "user:pass@tcp(localhost:3306)/hermod?sql_mode=ANSI", "user:pass@tcp(localhost:3306)/hermod?parseTime=true&sql_mode=ANSI"},
		// A '?' in the password is not where the parameters start.
		{"mysql", "user:p?ss@tcp(localhost:3306)/hermod", "user:p?ss@tcp(localhost:3306)/hermod?parseTime=true&" + mode},
		{"pgx", "postgres://u:p@h/db", "postgres://u:p@h/db"},
		{"sqlite", "hermod.db", "hermod.db"},
	}
	for _, tt := range tests {
		if got := PlatformDSN(tt.driver, tt.in); got != tt.want {
			t.Errorf("PlatformDSN(%q, %q) = %q, want %q", tt.driver, tt.in, got, tt.want)
		}
	}
}

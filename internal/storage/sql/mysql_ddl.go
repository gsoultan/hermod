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
	"regexp"
	"strings"
	"sync"
)

// The catalogue's DDL is written once, in the types SQLite and PostgreSQL
// share. MySQL and MariaDB accept the same statements only after four changes,
// which mysqlDDL makes as each statement is prepared, so there is still one
// spelling of every table to keep up to date:
//
//   - A TEXT column cannot be a key. The first table, sources, was refused with
//     error 1170 ("BLOB/TEXT column 'id' used in key specification without a
//     key length"), so Hermod could not start on either engine. A column that
//     is a primary key or unique becomes VARCHAR(255), and so does one with a
//     DEFAULT, which MySQL refuses on TEXT (error 1101). An indexed TEXT column
//     is indexed on its first 255 characters instead.
//   - TEXT and BLOB hold 64 KiB there, against a gigabyte on the other
//     engines. A workflow's nodes, a trace step's payload or a dead letter
//     would be cut off or refused past that, so the rest become LONGTEXT and
//     LONGBLOB.
//   - TIMESTAMP keeps whole seconds, stops in 2038 and is converted through the
//     session time zone. DATETIME(6) keeps what the other engines keep:
//     microseconds, any year, the value as written.
//   - "key", "schema" and "schemas" are reserved words there, and name a
//     column and a table here. mysqlQuoteReserved quotes them in every
//     statement, not only the DDL: the queries that read them were refused too.
//
// Tables are created with a binary collation. MySQL's default compares text
// without regard to case, so "Admin" and "admin" would be one user name, and a
// lookup by id would match ids differing only in case. SQLite and PostgreSQL
// compare bytes; this keeps all of them giving the same answers.
//
// CREATE INDEX IF NOT EXISTS is MariaDB syntax MySQL refuses, so it loses the
// IF NOT EXISTS here. Init already ignores index errors, and "it is already
// there" (1061) is the one a restart produces.

const (
	mysqlKeyType     = "VARCHAR(255)"
	mysqlIndexPrefix = "(255)"
	mysqlTableSuffix = " DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin"
)

// mysqlReserved are the identifiers in Hermod's SQL that MySQL and MariaDB
// reserve. They are matched as written, in lower case, so the KEY of
// "PRIMARY KEY" and "ON DUPLICATE KEY" is left alone.
var mysqlReserved = map[string]bool{"key": true, "schema": true, "schemas": true}

var (
	mysqlAlterAddColumn = regexp.MustCompile(`(?is)^\s*ALTER\s+TABLE\s+(\S+)\s+ADD\s+COLUMN\s+(\S+)\s+(.+)$`)
	mysqlCreateIndex    = regexp.MustCompile(`(?is)^\s*CREATE\s+(UNIQUE\s+)?INDEX\s+(?:IF\s+NOT\s+EXISTS\s+)?(\S+)\s+ON\s+(\w+)\s*\((.*)\)\s*$`)
	mysqlKeyList        = regexp.MustCompile(`(?is)^(PRIMARY\s+KEY|UNIQUE)\s*\((.*)\)\s*$`)
)

// mysqlDDL returns q as MySQL and MariaDB need it. Statements other than
// CREATE TABLE, ALTER TABLE ... ADD COLUMN and CREATE INDEX come back as they
// were.
func mysqlDDL(q string) string {
	trimmed := strings.TrimSpace(q)
	upper := strings.ToUpper(trimmed)
	switch {
	case strings.HasPrefix(upper, "CREATE TABLE"):
		return mysqlCreateTable(trimmed)
	case strings.HasPrefix(upper, "ALTER TABLE"):
		return mysqlAddColumn(trimmed)
	case strings.HasPrefix(upper, "CREATE INDEX"), strings.HasPrefix(upper, "CREATE UNIQUE INDEX"):
		return mysqlIndex(trimmed)
	}
	return q
}

func mysqlCreateTable(q string) string {
	table, body, ok := parseCreateTable(q)
	if !ok {
		return q
	}
	defs := splitColumnDefs(body)
	keyed := mysqlKeyedColumns(defs)
	out := make([]string, 0, len(defs))
	for _, def := range defs {
		out = append(out, mysqlColumnDef(def, keyed))
	}
	return "CREATE TABLE IF NOT EXISTS " + table + " (" + strings.Join(out, ", ") + ")" + mysqlTableSuffix
}

func mysqlAddColumn(q string) string {
	m := mysqlAlterAddColumn.FindStringSubmatch(q)
	if m == nil {
		return q
	}
	return "ALTER TABLE " + m[1] + " ADD COLUMN " + m[2] + " " + mysqlColumnType(m[3], false)
}

func mysqlIndex(q string) string {
	m := mysqlCreateIndex.FindStringSubmatch(q)
	if m == nil {
		return q
	}
	unique, name, table := m[1], m[2], m[3]
	long := mysqlLongTextColumns()[table]
	cols := splitColumnDefs(m[4])
	for i, col := range cols {
		fields := strings.Fields(col)
		if len(fields) == 0 {
			continue
		}
		if long[strings.ToLower(fields[0])] {
			fields[0] += mysqlIndexPrefix
		}
		cols[i] = strings.Join(fields, " ")
	}
	return "CREATE " + strings.ToUpper(unique) + "INDEX " + name + " ON " + table + "(" + strings.Join(cols, ", ") + ")"
}

// mysqlKeyedColumns names the columns of a table body that are part of a
// primary key or a unique constraint, inline or table-level.
func mysqlKeyedColumns(defs []string) map[string]bool {
	keyed := map[string]bool{}
	for _, def := range defs {
		def = strings.TrimSpace(def)
		if m := mysqlKeyList.FindStringSubmatch(def); m != nil {
			for _, col := range strings.Split(m[2], ",") {
				keyed[strings.ToLower(strings.TrimSpace(col))] = true
			}
			continue
		}
		fields := strings.Fields(def)
		if len(fields) < 2 {
			continue
		}
		rest := strings.ToUpper(strings.Join(fields[1:], " "))
		if strings.Contains(rest, "PRIMARY KEY") || strings.Contains(rest, "UNIQUE") {
			keyed[strings.ToLower(fields[0])] = true
		}
	}
	return keyed
}

func mysqlColumnDef(def string, keyed map[string]bool) string {
	def = strings.TrimSpace(def)
	if m := mysqlKeyList.FindStringSubmatch(def); m != nil {
		return strings.ToUpper(m[1]) + " (" + strings.TrimSpace(m[2]) + ")"
	}
	fields := strings.Fields(def)
	if len(fields) < 2 {
		return def
	}
	name := fields[0]
	return name + " " + mysqlColumnType(strings.Join(fields[1:], " "), keyed[strings.ToLower(name)])
}

// mysqlColumnType rewrites the type at the start of a column definition and
// keeps the constraints after it.
func mysqlColumnType(colType string, keyed bool) string {
	fields := strings.Fields(colType)
	if len(fields) == 0 {
		return colType
	}
	rest := fields[1:]
	switch strings.ToUpper(fields[0]) {
	case "TEXT":
		fields[0] = "LONGTEXT"
		if keyed || mysqlHasDefault(rest) {
			fields[0] = mysqlKeyType
		}
	case "BLOB":
		fields[0] = "LONGBLOB"
	case "TIMESTAMP":
		fields[0] = "DATETIME(6)"
		for i, f := range rest {
			if strings.EqualFold(f, "CURRENT_TIMESTAMP") {
				rest[i] = "CURRENT_TIMESTAMP(6)"
			}
		}
	}
	return strings.Join(fields, " ")
}

func mysqlHasDefault(constraints []string) bool {
	for _, f := range constraints {
		if strings.EqualFold(f, "DEFAULT") {
			return true
		}
	}
	return false
}

// mysqlQuoteReserved puts backticks round the words in mysqlReserved where they
// stand alone, outside string literals and identifiers already quoted.
func mysqlQuoteReserved(q string) string {
	var b strings.Builder
	b.Grow(len(q) + 8)
	for i := 0; i < len(q); {
		c := q[i]
		if c == '\'' || c == '`' {
			end := mysqlQuotedEnd(q, i)
			b.WriteString(q[i:end])
			i = end
			continue
		}
		if !isIdentByte(c) {
			b.WriteByte(c)
			i++
			continue
		}
		j := i
		for j < len(q) && isIdentByte(q[j]) {
			j++
		}
		word := q[i:j]
		if mysqlReserved[word] {
			word = "`" + word + "`"
		}
		b.WriteString(word)
		i = j
	}
	return b.String()
}

// mysqlQuotedEnd returns the index just past the quoted run starting at i. A
// doubled quote inside it is part of the run.
func mysqlQuotedEnd(q string, i int) int {
	quote := q[i]
	for j := i + 1; j < len(q); j++ {
		if q[j] != quote {
			continue
		}
		if j+1 < len(q) && q[j+1] == quote {
			j++
			continue
		}
		return j + 1
	}
	return len(q)
}

func isIdentByte(c byte) bool {
	return c == '_' || c == '$' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// mysqlLongTextColumns maps each table to the columns that are LONGTEXT on
// MySQL, which is what an index has to give a prefix length. It is read from
// the same DDL Init runs, so a column added there is covered here.
var mysqlLongTextColumns = sync.OnceValue(func() map[string]map[string]bool {
	tables := map[string]map[string]bool{}
	for _, query := range commonQueries {
		table, body, ok := parseCreateTable(query)
		if !ok {
			continue
		}
		defs := splitColumnDefs(body)
		keyed := mysqlKeyedColumns(defs)
		long := map[string]bool{}
		for _, def := range defs {
			fields := strings.Fields(def)
			if len(fields) < 2 || mysqlKeyList.MatchString(strings.TrimSpace(def)) {
				continue
			}
			name := strings.ToLower(fields[0])
			if strings.HasPrefix(mysqlColumnType(strings.Join(fields[1:], " "), keyed[name]), "LONGTEXT") {
				long[name] = true
			}
		}
		tables[table] = long
	}
	return tables
})

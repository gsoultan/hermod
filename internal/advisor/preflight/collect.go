// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package preflight

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Timeout bounds one pre-flight. Every query reads settings or catalogs.
const Timeout = 10 * time.Second

// Options is what the checks need to know about the source.
type Options struct {
	// Slot is the PostgreSQL replication slot the source will use.
	Slot string
	// Tables are the captured tables, as the source config lists them.
	Tables []string
}

// Run checks the database db reaches for change capture. driver is the
// database/sql driver name: pgx, mysql or sqlserver. Nothing is changed.
func Run(ctx context.Context, driver string, db *sql.DB, o Options) (Report, error) {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	switch driver {
	case "pgx":
		f, err := readPostgres(ctx, db, o)
		if err != nil {
			return Report{}, err
		}
		return assessPostgres(f), nil
	case "mysql":
		f, err := readMySQL(ctx, db)
		if err != nil {
			return Report{}, err
		}
		return assessMySQL(f), nil
	case "sqlserver":
		f, err := readSQLServer(ctx, db, o)
		if err != nil {
			return Report{}, err
		}
		return assessSQLServer(f), nil
	}
	return Report{}, ErrUnsupported
}

// SplitTables reads a source's comma-separated table list.
func SplitTables(list string) []string {
	var out []string
	for t := range strings.SplitSeq(list, ",") {
		if t = strings.TrimSpace(t); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func schemaAndName(table, defaultSchema string) (string, string) {
	if s, n, ok := strings.Cut(table, "."); ok {
		return s, n
	}
	return defaultSchema, table
}

const pgServerSQL = `SELECT current_setting('wal_level'),
	current_setting('max_replication_slots')::int,
	(SELECT count(*) FROM pg_replication_slots)::int,
	EXISTS (SELECT 1 FROM pg_replication_slots WHERE slot_name = $1),
	current_setting('max_wal_senders')::int,
	(SELECT count(*) FROM pg_stat_replication)::int,
	current_user,
	(SELECT rolreplication OR rolsuper FROM pg_roles WHERE rolname = current_user)
	  OR EXISTS (SELECT 1 FROM pg_roles r
	             WHERE r.rolname IN ('rds_replication', 'cloudsqlsuperuser', 'azure_pg_admin')
	               AND pg_has_role(current_user, r.oid, 'member'))`

const pgTableSQL = `SELECT c.relreplident::text,
	EXISTS (SELECT 1 FROM pg_index i WHERE i.indrelid = c.oid AND i.indisprimary),
	coalesce((SELECT string_agg(a.attname, ',' ORDER BY a.attnum) FROM pg_attribute a
	          WHERE a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
	            AND a.attlen = -1 AND a.attstorage IN ('x', 'e')), '')
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = $1 AND c.relname = $2 AND c.relkind IN ('r', 'p')`

func readPostgres(ctx context.Context, db *sql.DB, o Options) (pgFacts, error) {
	var f pgFacts
	err := db.QueryRowContext(ctx, pgServerSQL, o.Slot).Scan(&f.WALLevel, &f.MaxSlots, &f.UsedSlots, &f.SlotExists,
		&f.MaxSenders, &f.UsedSenders, &f.User, &f.CanReplicate)
	if err != nil {
		return f, fmt.Errorf("could not read the server's settings: %w", err)
	}
	for _, name := range o.Tables {
		t := pgTable{}
		t.Schema, t.Name = schemaAndName(name, "public")
		var large string
		err := db.QueryRowContext(ctx, pgTableSQL, t.Schema, t.Name).Scan(&t.Identity, &t.HasKey, &large)
		switch {
		case errors.Is(err, sql.ErrNoRows):
		case err != nil:
			return f, fmt.Errorf("could not read table %s: %w", name, err)
		default:
			t.Exists = true
			t.LargeColumns = SplitTables(large)
		}
		f.Tables = append(f.Tables, t)
	}
	return f, nil
}

func readMySQL(ctx context.Context, db *sql.DB) (myFacts, error) {
	var f myFacts
	vars, err := globalVariables(ctx, db)
	if err != nil {
		return f, fmt.Errorf("could not read the server's settings: %w", err)
	}
	f.LogBin = strings.EqualFold(vars["log_bin"], "ON")
	f.Format, f.RowImage = vars["binlog_format"], vars["binlog_row_image"]
	f.GTIDMode = vars["gtid_mode"]
	f.ExpireSeconds = expireSeconds(vars)

	var user, host string
	if err := db.QueryRowContext(ctx, "SELECT SUBSTRING_INDEX(CURRENT_USER(), '@', 1), SUBSTRING_INDEX(CURRENT_USER(), '@', -1)").Scan(&user, &host); err != nil {
		return f, fmt.Errorf("could not read the account: %w", err)
	}
	f.Account = "'" + strings.ReplaceAll(user, "'", "''") + "'@'" + strings.ReplaceAll(host, "'", "''") + "'"
	grants, err := db.QueryContext(ctx, "SHOW GRANTS")
	if err != nil {
		return f, fmt.Errorf("could not read the account's grants: %w", err)
	}
	defer func() { _ = grants.Close() }()
	for grants.Next() {
		var g string
		if err := grants.Scan(&g); err != nil {
			return f, err
		}
		f.Grants = append(f.Grants, g)
	}
	return f, grants.Err()
}

func globalVariables(ctx context.Context, db *sql.DB) (map[string]string, error) {
	rows, err := db.QueryContext(ctx, "SHOW GLOBAL VARIABLES WHERE Variable_name IN "+
		"('log_bin', 'binlog_format', 'binlog_row_image', 'binlog_expire_logs_seconds', 'expire_logs_days', 'gtid_mode')")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	vars := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		vars[strings.ToLower(k)] = v
	}
	return vars, rows.Err()
}

// expireSeconds reads binlog_expire_logs_seconds, or expire_logs_days on
// servers that predate it. Either at 0 means kept until purged.
func expireSeconds(vars map[string]string) int64 {
	var secs, days float64
	_, _ = fmt.Sscan(vars["binlog_expire_logs_seconds"], &secs)
	_, _ = fmt.Sscan(vars["expire_logs_days"], &days)
	if secs > 0 {
		return int64(secs)
	}
	return int64(days * 86400)
}

const msTableSQL = `SELECT t.is_tracked_by_cdc FROM sys.tables t JOIN sys.schemas s ON s.schema_id = t.schema_id
WHERE s.name = @p1 AND t.name = @p2`

const msUncapturedSQL = `SELECT c.name FROM sys.tables t JOIN sys.schemas s ON s.schema_id = t.schema_id
JOIN sys.columns c ON c.object_id = t.object_id
WHERE s.name = @p1 AND t.name = @p2 AND NOT EXISTS (
	SELECT 1 FROM cdc.change_tables ct JOIN cdc.captured_columns cc ON cc.object_id = ct.object_id
	WHERE ct.source_object_id = t.object_id AND cc.column_name = c.name)
ORDER BY c.column_id`

func readSQLServer(ctx context.Context, db *sql.DB, o Options) (msFacts, error) {
	var f msFacts
	var edition int
	err := db.QueryRowContext(ctx, "SELECT is_cdc_enabled, CAST(SERVERPROPERTY('EngineEdition') AS int) FROM sys.databases WHERE name = DB_NAME()").
		Scan(&f.DatabaseCDC, &edition)
	if err != nil {
		return f, fmt.Errorf("could not read the database's settings: %w", err)
	}
	f.NoAgent = edition == 5 // Azure SQL Database
	if !f.NoAgent {
		// Needs VIEW SERVER STATE; without it the state stays unknown.
		_ = db.QueryRowContext(ctx, "SELECT TOP 1 status_desc FROM sys.dm_server_services WHERE servicename LIKE 'SQL Server Agent%'").Scan(&f.Agent)
	}
	for _, name := range o.Tables {
		t := msTable{}
		t.Schema, t.Name = schemaAndName(name, "dbo")
		err := db.QueryRowContext(ctx, msTableSQL, t.Schema, t.Name).Scan(&t.Tracked)
		switch {
		case errors.Is(err, sql.ErrNoRows):
		case err != nil:
			return f, fmt.Errorf("could not read table %s: %w", name, err)
		default:
			t.Exists = true
		}
		if t.Tracked {
			if t.Uncaptured, err = uncaptured(ctx, db, t); err != nil {
				return f, err
			}
		}
		f.Tables = append(f.Tables, t)
	}
	return f, nil
}

func uncaptured(ctx context.Context, db *sql.DB, t msTable) ([]string, error) {
	rows, err := db.QueryContext(ctx, msUncapturedSQL, t.Schema, t.Name)
	if err != nil {
		return nil, fmt.Errorf("could not read the captured columns of %s: %w", t.label(), err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

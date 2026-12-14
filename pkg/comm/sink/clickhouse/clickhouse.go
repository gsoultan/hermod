// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package clickhouse

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/gsoultan/caduceus/clickhouse"
	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/infra/chdriver"
	"github.com/gsoultan/hermod/pkg/infra/evaluator"
	"github.com/gsoultan/hermod/pkg/infra/sqlident"
	"github.com/gsoultan/hermod/pkg/infra/sqlutil"
)

type ClickHouseSink struct {
	addr             string
	database         string
	conn             *clickhouse.Pool
	mu               sync.Mutex
	verifiedTables   sync.Map
	tableName        string
	mappings         []sqlutil.ColumnMapping
	useExistingTable bool
	deleteStrategy   string
	softDeleteColumn string
	softDeleteValue  string
	operationMode    string
	autoTruncate     bool
	autoSync         bool
}

func NewClickHouseSink(addr string, database string, tableName string, mappings []sqlutil.ColumnMapping, useExistingTable bool, deleteStrategy string, softDeleteColumn string, softDeleteValue string, operationMode string, autoTruncate bool, autoSync bool) *ClickHouseSink {
	if operationMode == "" {
		operationMode = "auto"
	}
	return &ClickHouseSink{
		addr:             addr,
		database:         database,
		tableName:        tableName,
		mappings:         mappings,
		useExistingTable: useExistingTable,
		deleteStrategy:   deleteStrategy,
		softDeleteColumn: softDeleteColumn,
		softDeleteValue:  softDeleteValue,
		operationMode:    operationMode,
		autoTruncate:     autoTruncate,
		autoSync:         autoSync,
	}
}

// qcol quotes a mapped column name, refusing one that cannot be quoted safely.
//
// The mapped path pasted TargetColumn straight into INSERT, ALTER TABLE and
// CREATE TABLE with no quoting at all, so a name containing a quote character
// ended its own identifier and the rest was read as SQL. Confirmed against a
// real server: the injected text came back in ClickHouse's own parse error,
// having been assembled into the CREATE TABLE verbatim.
//
// sqlutil.QuoteIdent validates the name and escapes the quote, which is the
// rule SECURITY.md states and the other SQL sinks follow.
func qcol(name string) (string, error) {
	quoted, err := sqlutil.QuoteIdent("clickhouse", name)
	if err != nil {
		return "", fmt.Errorf("invalid column name %q: %w", name, err)
	}
	return quoted, nil
}

func (s *ClickHouseSink) Write(ctx context.Context, msg hermod.Message) error {
	return s.WriteBatch(ctx, []hermod.Message{msg})
}

// resolveTable returns the table to write to, refusing a name that cannot
// safely be part of a statement.
//
// Identifiers cannot be bound as parameters, so this one is interpolated into
// CREATE TABLE, INSERT and ALTER TABLE ... DELETE. When the sink is not pinned
// to a table the name comes from the *message*, and a message's table
// originates upstream — on the wire, for a webhook or a generic source.
//
// Without this check a message chose the table, its schema and its engine: a
// name of `pwned (id String) ENGINE = Memory --` produced one entirely legal
// CREATE TABLE and left `pwned` sitting in the destination. A semicolon is
// rejected by ClickHouse, but a single statement is not, so the server is no
// defence here.
//
// The PostgreSQL sink has done this since a comment in it explained why; this
// is the same check, for the same reason.
func (s *ClickHouseSink) resolveTable(msg hermod.Message) (string, error) {
	name := s.tableName
	if name == "" && msg != nil {
		name = msg.Table()
	}
	if name == "" {
		return "", errors.New("clickhouse sink: no table configured and the message names none")
	}
	if err := sqlident.Validate(name); err != nil {
		return "", fmt.Errorf("clickhouse sink: refusing to build a statement around table "+
			"name %q: %w", name, err)
	}
	return name, nil
}

func (s *ClickHouseSink) WriteBatch(ctx context.Context, msgs []hermod.Message) error {
	// Filter nil messages
	filtered := make([]hermod.Message, 0, len(msgs))
	for _, m := range msgs {
		if m != nil {
			filtered = append(filtered, m)
		}
	}
	msgs = filtered

	if len(msgs) == 0 {
		return nil
	}
	if s.conn == nil {
		if err := s.init(ctx); err != nil {
			return err
		}
	}

	table, err := s.resolveTable(msgs[0])
	if err != nil {
		return err
	}

	if err := s.ensureTable(ctx, table); err != nil {
		return fmt.Errorf("ensure table %s: %w", table, err)
	}

	// Separate deletes from inserts
	var inserts []hermod.Message
	var deletes []hermod.Message

	for _, msg := range msgs {
		op := msg.Operation()
		if s.operationMode != "auto" && s.operationMode != "" {
			switch s.operationMode {
			case "insert", "upsert", "update":
				op = hermod.OpCreate
			case "delete":
				op = hermod.OpDelete
			}
		}

		if op == hermod.OpDelete {
			deletes = append(deletes, msg)
		} else {
			inserts = append(inserts, msg)
		}
	}

	if len(deletes) > 0 && s.deleteStrategy != "ignore" {
		for _, msg := range deletes {
			if len(s.mappings) > 0 {
				if err := s.deleteMapped(ctx, table, msg); err != nil {
					return err
				}
			} else {
				// Default hard delete
				query := fmt.Sprintf("ALTER TABLE %s.%s DELETE WHERE id = ?", s.database, table)
				if err := s.exec(ctx, query, msg.ID()); err != nil {
					return fmt.Errorf("clickhouse delete error: %w", err)
				}
			}
		}
	}

	if len(inserts) == 0 {
		return nil
	}

	var query string
	if len(s.mappings) > 0 {
		var insertCols []string
		for _, m := range s.mappings {
			if m.IsIdentity || m.SourceField == "" {
				continue
			}
			q, err := qcol(m.TargetColumn)
			if err != nil {
				return err
			}
			insertCols = append(insertCols, q)
		}
		query = fmt.Sprintf("INSERT INTO %s.%s (%s) VALUES", s.database, table, strings.Join(insertCols, ", "))
	} else {
		// The statement ends in VALUES itself: caduceus adds it only when the
		// text has no "VALUES" anywhere, and a table named like order_values
		// has one, so the INSERT went out without it and was a syntax error.
		query = fmt.Sprintf("INSERT INTO %s.%s (id, data) VALUES", s.database, table)
	}

	batch, err := s.conn.PrepareBatch(ctx, query)
	if err != nil {
		return err
	}
	// An Append that fails leaves the INSERT begun; Abort ends it and gives
	// the connection back. After Send it does nothing.
	defer func() { _ = batch.Abort() }()
	columns := batch.Columns()

	// inserts, not msgs.
	//
	// This walked every message in the batch, so a delete was issued above and
	// then the very same row appended straight back here. ClickHouse makes that
	// permanent rather than merely late: ALTER TABLE ... DELETE is an
	// asynchronous mutation over the parts that exist when it is created, and
	// the re-insert lands in a new part the mutation never covers. A CDC stream
	// carrying an insert and a delete in one batch — which is most of them —
	// left the deleted row in place, with no error anywhere.
	for _, msg := range inserts {
		if len(s.mappings) > 0 {
			var args []any
			for _, m := range s.mappings {
				if m.SourceField == "" {
					continue
				}
				val := evaluator.GetMsgValByPath(msg, m.SourceField)
				if m.IsIdentity && (val == nil || val == "" || val == 0) {
					continue
				}
				args = append(args, val)
			}
			coerce(args, columns)
			if err := batch.Append(args...); err != nil {
				return err
			}
		} else {
			if err := batch.Append(msg.ID(), string(msg.Payload())); err != nil {
				return err
			}
		}
	}

	res, err := batch.Send()
	if err != nil {
		return err
	}
	hermod.AnswerTo(ctx).Add("rows_affected", res.RowsAffected())
	return nil
}

func (s *ClickHouseSink) deleteMapped(ctx context.Context, table string, msg hermod.Message) error {
	data := msg.Data()
	if data == nil {
		if len(msg.Before()) > 0 {
			_ = json.Unmarshal(msg.Before(), &data)
		} else if len(msg.Payload()) > 0 {
			_ = json.Unmarshal(msg.Payload(), &data)
		}
	}

	var pks []string
	var args []any

	for _, m := range s.mappings {
		if m.IsPrimaryKey {
			val := evaluator.GetMsgValByPath(msg, m.SourceField)
			q, err := qcol(m.TargetColumn)
			if err != nil {
				return err
			}
			pks = append(pks, q+" = ?")
			args = append(args, val)
		}
	}

	if len(pks) == 0 {
		query := fmt.Sprintf("ALTER TABLE %s.%s DELETE WHERE id = ?", s.database, table)
		return s.exec(ctx, query, msg.ID())
	}

	if s.deleteStrategy == "soft_delete" && s.softDeleteColumn != "" {
		query := fmt.Sprintf("ALTER TABLE %s.%s UPDATE %s = ? WHERE %s",
			s.database, table, s.softDeleteColumn, strings.Join(pks, " AND "))
		updateArgs := append([]any{s.softDeleteValue}, args...)
		return s.exec(ctx, query, updateArgs...)
	}

	query := fmt.Sprintf("ALTER TABLE %s.%s DELETE WHERE %s", s.database, table, strings.Join(pks, " AND "))
	return s.exec(ctx, query, args...)
}

func (s *ClickHouseSink) init(ctx context.Context) error {
	s.mu.Lock()
	if s.conn != nil {
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()

	conn, err := chdriver.NewPoolAddr(ctx, s.addr, s.database)
	if err != nil {
		return fmt.Errorf("failed to connect to clickhouse: %w", err)
	}

	if err := conn.Ping(ctx); err != nil {
		conn.Close()
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn != nil {
		conn.Close()
		return nil
	}
	s.conn = conn
	return nil
}

func (s *ClickHouseSink) Ping(ctx context.Context) error {
	s.mu.Lock()
	conn := s.conn
	s.mu.Unlock()
	if conn == nil {
		if err := s.init(ctx); err != nil {
			return err
		}
		s.mu.Lock()
		conn = s.conn
		s.mu.Unlock()
	}
	return conn.Ping(ctx)
}

func (s *ClickHouseSink) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn != nil {
		s.conn.Close()
		s.conn = nil
	}
	return nil
}

func (s *ClickHouseSink) DiscoverDatabases(ctx context.Context) ([]string, error) {
	if s.conn == nil {
		if err := s.init(ctx); err != nil {
			return nil, err
		}
	}

	rows, err := s.conn.Query(ctx, "SHOW DATABASES")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var databases []string
	for rows.Next() {
		var db string
		if err := rows.Scan(&db); err != nil {
			return nil, err
		}
		databases = append(databases, db)
	}
	return databases, nil
}

func (s *ClickHouseSink) DiscoverTables(ctx context.Context) ([]string, error) {
	if s.conn == nil {
		if err := s.init(ctx); err != nil {
			return nil, err
		}
	}

	rows, err := s.conn.Query(ctx, "SHOW TABLES")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var tables []string
	for rows.Next() {
		var table string
		if err := rows.Scan(&table); err != nil {
			return nil, err
		}
		tables = append(tables, table)
	}
	return tables, nil
}

func (s *ClickHouseSink) DiscoverColumns(ctx context.Context, table string) ([]hermod.ColumnInfo, error) {
	if s.conn == nil {
		if err := s.init(ctx); err != nil {
			return nil, err
		}
	}

	const query = "SELECT name, type, is_nullable = 'YES', is_in_primary_key, default_expression FROM system.columns WHERE table = ? AND database = ?"
	rows, err := s.conn.Query(ctx, query, table, s.database)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var columns []hermod.ColumnInfo
	for rows.Next() {
		var col hermod.ColumnInfo
		var def string
		var isNullable, isPK bool
		if err := rows.Scan(&col.Name, &col.Type, &isNullable, &isPK, &def); err != nil {
			return nil, err
		}
		col.IsNullable = isNullable
		col.IsPK = isPK
		col.IsIdentity = strings.Contains(strings.ToLower(def), "generateuuidv4") || strings.Contains(strings.ToLower(def), "nextval")
		col.Default = def
		columns = append(columns, col)
	}
	return columns, nil
}

func (s *ClickHouseSink) ensureTable(ctx context.Context, table string) error {
	if _, ok := s.verifiedTables.Load(table); ok {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.verifiedTables.Load(table); ok {
		return nil
	}

	// Ensure database exists
	dbQuery := "CREATE DATABASE IF NOT EXISTS " + s.database
	// Errors are ignored: the user might not have permission to create it.
	_ = s.exec(ctx, dbQuery)

	// Check if table exists
	var count uint64
	checkQuery := "SELECT count() FROM system.tables WHERE database = ? AND name = ?"
	_ = s.conn.QueryRow(ctx, checkQuery, s.database, table).Scan(&count)
	exists := count > 0

	if exists {
		if s.autoTruncate {
			if err := s.exec(ctx, fmt.Sprintf("TRUNCATE TABLE %s.%s", s.database, table)); err != nil {
				return fmt.Errorf("truncate table %s: %w", table, err)
			}
		}
		if s.autoSync && len(s.mappings) > 0 {
			if err := s.syncColumns(ctx, table); err != nil {
				return fmt.Errorf("sync columns %s: %w", table, err)
			}
		}
	} else {
		// Ensure table exists
		var tableQuery string
		if len(s.mappings) > 0 {
			var cols []string
			var orderBy []string
			for _, m := range s.mappings {
				dataType := m.DataType
				if dataType == "" {
					dataType = "String"
				}
				if m.IsIdentity && strings.EqualFold(dataType, "UUID") {
					dataType = "UUID DEFAULT generateUUIDv4()"
				}
				if m.IsNullable && !strings.HasPrefix(strings.ToLower(dataType), "nullable") {
					dataType = fmt.Sprintf("Nullable(%s)", dataType)
				}
				q, err := qcol(m.TargetColumn)
				if err != nil {
					return err
				}
				cols = append(cols, fmt.Sprintf("%s %s", q, dataType))
				if m.IsPrimaryKey {
					qOrder, err := qcol(m.TargetColumn)
					if err != nil {
						return err
					}
					orderBy = append(orderBy, qOrder)
				}
			}
			if len(orderBy) == 0 {
				orderBy = append(orderBy, s.mappings[0].TargetColumn)
			}
			tableQuery = fmt.Sprintf("CREATE TABLE %s.%s (%s) ENGINE = MergeTree() ORDER BY (%s)",
				s.database, table, strings.Join(cols, ", "), strings.Join(orderBy, ", "))
		} else {
			tableQuery = fmt.Sprintf("CREATE TABLE %s.%s (id String, data String) ENGINE = MergeTree() ORDER BY id", s.database, table)
		}

		if err := s.exec(ctx, tableQuery); err != nil {
			return fmt.Errorf("create table: %w", err)
		}
	}

	s.verifiedTables.Store(table, true)
	return nil
}

func (s *ClickHouseSink) syncColumns(ctx context.Context, table string) error {
	currentCols, err := s.DiscoverColumns(ctx, table)
	if err != nil {
		return err
	}

	colMap := make(map[string]hermod.ColumnInfo)
	for _, col := range currentCols {
		colMap[col.Name] = col
	}

	for _, m := range s.mappings {
		_, exists := colMap[m.TargetColumn]
		if !exists {
			dataType := m.DataType
			if dataType == "" {
				dataType = "String"
			}
			if m.IsNullable && !strings.HasPrefix(strings.ToLower(dataType), "nullable") {
				dataType = fmt.Sprintf("Nullable(%s)", dataType)
			}
			q, err := qcol(m.TargetColumn)
			if err != nil {
				return err
			}
			alterQuery := fmt.Sprintf("ALTER TABLE %s.%s ADD COLUMN %s %s", s.database, table, q, dataType)
			if err := s.exec(ctx, alterQuery); err != nil {
				return err
			}
		}
	}
	return nil
}

// exec runs a statement whose result Hermod does not read.
func (s *ClickHouseSink) exec(ctx context.Context, query string, args ...any) error {
	_, err := s.conn.Exec(ctx, query, args...)
	return err
}

// coerce converts each mapped value to what clickhouse-go accepted for its
// column (chdriver.Coerce): a null into a column that is not Nullable is the
// type's default, a JSON number into an integer column is truncated.
func coerce(args []any, columns []clickhouse.Column) {
	for i := range min(len(args), len(columns)) {
		args[i] = chdriver.Coerce(args[i], columns[i].Type)
	}
}

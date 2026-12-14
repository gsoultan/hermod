// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package snowflake

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/infra/evaluator"
	"github.com/gsoultan/hermod/pkg/infra/sqlident"
	"github.com/gsoultan/hermod/pkg/infra/sqlutil"
	// Registers the "snowflake" database/sql driver that init opens.
	_ "github.com/snowflakedb/gosnowflake/v2"
)

// Sink implements the hermod.Sink interface for Snowflake.
type Sink struct {
	db               *sql.DB
	mu               sync.Mutex
	connString       string
	formatter        hermod.Formatter
	tableName        string
	mappings         []sqlutil.ColumnMapping
	useExistingTable bool
	deleteStrategy   string
	softDeleteColumn string
	softDeleteValue  string
	operationMode    string
}

func NewSink(connString string, formatter hermod.Formatter, tableName string, mappings []sqlutil.ColumnMapping, useExistingTable bool, deleteStrategy string, softDeleteColumn string, softDeleteValue string, operationMode string, autoTruncate bool, autoSync bool) *Sink {
	if operationMode == "" {
		operationMode = "auto"
	}
	return &Sink{
		connString:       connString,
		formatter:        formatter,
		tableName:        tableName,
		mappings:         mappings,
		useExistingTable: useExistingTable,
		deleteStrategy:   deleteStrategy,
		softDeleteColumn: softDeleteColumn,
		softDeleteValue:  softDeleteValue,
		operationMode:    operationMode,
	}
}

func (s *Sink) Write(ctx context.Context, msg hermod.Message) error {
	return s.WriteBatch(ctx, []hermod.Message{msg})
}

// resolveTable returns the table a message will be written to, refusing a name
// that cannot safely be part of a statement.
//
// When the sink is not pinned to a table the name comes from the message, and a
// message's table originates upstream — on the wire, for a webhook or a generic
// source — while every statement below interpolates it. This is the same check
// the PostgreSQL, ClickHouse and Cassandra sinks make.
func (s *Sink) resolveTable(msg hermod.Message) (string, error) {
	table := s.tableName
	if table == "" && msg != nil {
		table = msg.Table()
		if msg.Schema() != "" {
			table = fmt.Sprintf("%s.%s", msg.Schema(), table)
		}
	}
	if table == "" {
		return "", errors.New("snowflake sink: no table configured and the message names none")
	}
	if err := sqlident.Validate(table); err != nil {
		return "", fmt.Errorf("snowflake sink: refusing to build a statement around table "+
			"name %q: %w", table, err)
	}
	return table, nil
}

// qcol quotes a mapped column name, refusing one that cannot be quoted safely.
func qcol(name string) (string, error) {
	quoted, err := sqlutil.QuoteIdent("snowflake", name)
	if err != nil {
		return "", fmt.Errorf("invalid column name %q: %w", name, err)
	}
	return quoted, nil
}

func (s *Sink) WriteBatch(ctx context.Context, msgs []hermod.Message) error {
	if len(msgs) == 0 {
		return nil
	}

	// Names are checked before anything connects, deliberately. A rejected
	// identifier is the sink's own decision and should not depend on whether
	// the warehouse happens to be reachable — which is also what makes this
	// guard testable without a Snowflake account.
	for _, msg := range msgs {
		if msg == nil {
			continue
		}
		if _, err := s.resolveTable(msg); err != nil {
			return err
		}
	}
	for _, m := range s.mappings {
		if m.TargetColumn == "" {
			continue
		}
		if _, err := qcol(m.TargetColumn); err != nil {
			return err
		}
	}

	s.mu.Lock()
	db := s.db
	s.mu.Unlock()
	if db == nil {
		if err := s.init(ctx); err != nil {
			return err
		}
		s.mu.Lock()
		db = s.db
		s.mu.Unlock()
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback()

	// Prepare statement cache per table for this transaction
	stmts := make(map[string]*sql.Stmt)
	defer func() {
		for _, st := range stmts {
			_ = st.Close()
		}
	}()

	for _, msg := range msgs {
		if msg == nil {
			continue
		}

		table, err := s.resolveTable(msg)
		if err != nil {
			return err
		}

		op := msg.Operation()
		if s.operationMode != "auto" && s.operationMode != "" {
			switch s.operationMode {
			case "insert", "upsert", "update":
				op = hermod.OpCreate
			case "delete":
				op = hermod.OpDelete
			}
		}

		if op == "" {
			op = hermod.OpCreate
		}

		if op == hermod.OpDelete {
			if s.deleteStrategy == "ignore" {
				continue
			}
			if len(s.mappings) > 0 {
				if err := s.deleteMapped(ctx, tx, table, msg); err != nil {
					return err
				}
			} else {
				query := fmt.Sprintf("DELETE FROM %s WHERE id = ?", table)
				var res sql.Result
				res, err = tx.ExecContext(ctx, query, msg.ID())
				sqlutil.RecordResult(ctx, res)
				if err != nil {
					return fmt.Errorf("failed to execute delete for message %s: %w", msg.ID(), err)
				}
			}
			continue
		}

		if len(s.mappings) > 0 {
			if err := s.upsertMapped(ctx, tx, table, msg); err != nil {
				return err
			}
			continue
		}

		payload := msg.Payload()
		if s.formatter != nil {
			formatted, err := s.formatter.Format(msg)
			if err == nil {
				payload = formatted
			}
		}

		// Snowflake MERGE (UPSERT equivalent) — prepare per table
		key := "merge:" + table
		st := stmts[key]
		if st == nil {
			query := fmt.Sprintf(`
                MERGE INTO %s AS target
                USING (SELECT ? AS id, ? AS data) AS source
                ON target.id = source.id
                WHEN MATCHED THEN UPDATE SET target.data = source.data
                WHEN NOT MATCHED THEN INSERT (id, data) VALUES (source.id, source.data)
            `, table)
			st, err = tx.PrepareContext(ctx, query)
			if err != nil {
				return fmt.Errorf("prepare merge failed: %w", err)
			}
			stmts[key] = st
		}

		var res sql.Result
		res, err = st.ExecContext(ctx, msg.ID(), payload)
		sqlutil.RecordResult(ctx, res)
		if err != nil {
			return fmt.Errorf("failed to execute merge for message %s: %w", msg.ID(), err)
		}
	}

	return tx.Commit()
}

func (s *Sink) deleteMapped(ctx context.Context, tx *sql.Tx, table string, msg hermod.Message) error {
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
		query := fmt.Sprintf("DELETE FROM %s WHERE id = ?", table)
		res, err := tx.ExecContext(ctx, query, msg.ID())
		sqlutil.RecordResult(ctx, res)
		return err
	}

	if s.deleteStrategy == "soft_delete" && s.softDeleteColumn != "" {
		query := fmt.Sprintf("UPDATE %s SET %s = ? WHERE %s",
			table, s.softDeleteColumn, strings.Join(pks, " AND "))
		updateArgs := append([]any{s.softDeleteValue}, args...)
		res, err := tx.ExecContext(ctx, query, updateArgs...)
		sqlutil.RecordResult(ctx, res)
		return err
	}

	query := fmt.Sprintf("DELETE FROM %s WHERE %s", table, strings.Join(pks, " AND "))
	res, err := tx.ExecContext(ctx, query, args...)
	sqlutil.RecordResult(ctx, res)
	return err
}

func (s *Sink) init(ctx context.Context) error {
	s.mu.Lock()
	if s.db != nil {
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()

	db, err := sql.Open("snowflake", s.connString)
	if err != nil {
		return err
	}
	// Conservative pool defaults
	db.SetMaxOpenConns(20)
	db.SetMaxIdleConns(10)
	db.SetConnMaxIdleTime(60 * time.Second)

	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil {
		db.Close()
		return nil
	}
	s.db = db
	return nil
}

func (s *Sink) Ping(ctx context.Context) error {
	s.mu.Lock()
	db := s.db
	s.mu.Unlock()
	if db == nil {
		if err := s.init(ctx); err != nil {
			return err
		}
		s.mu.Lock()
		db = s.db
		s.mu.Unlock()
	}
	return db.PingContext(ctx)
}

func (s *Sink) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil {
		err := s.db.Close()
		s.db = nil
		return err
	}
	return nil
}

func (s *Sink) DiscoverColumns(ctx context.Context, table string) ([]hermod.ColumnInfo, error) {
	s.mu.Lock()
	db := s.db
	s.mu.Unlock()
	if db == nil {
		if err := s.init(ctx); err != nil {
			return nil, err
		}
		s.mu.Lock()
		db = s.db
		s.mu.Unlock()
	}

	// In Snowflake, we use DESCRIBE TABLE
	query := "DESCRIBE TABLE " + table
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var columns []hermod.ColumnInfo
	for rows.Next() {
		var col hermod.ColumnInfo
		var kind, isNull, def, isPK, isUnique, check, expr, comment, policy string
		// Snowflake DESC TABLE columns: name, type, kind, null?, default, primary key, unique key, check, expression, comment, policy name
		if err := rows.Scan(&col.Name, &col.Type, &kind, &isNull, &def, &isPK, &isUnique, &check, &expr, &comment, &policy); err != nil {
			return nil, err
		}
		col.IsNullable = isNull == "Y"
		col.IsPK = isPK == "Y"
		col.IsIdentity = strings.Contains(strings.ToUpper(def), "AUTOINCREMENT") || strings.Contains(strings.ToUpper(def), "IDENTITY")
		col.Default = def
		columns = append(columns, col)
	}
	return columns, nil
}

func (s *Sink) upsertMapped(ctx context.Context, tx *sql.Tx, table string, msg hermod.Message) error {
	data := msg.Data()
	if data == nil {
		if err := json.Unmarshal(msg.Payload(), &data); err != nil {
			return fmt.Errorf("failed to parse message data: %w", err)
		}
	}

	var cols []string
	var selectCols []string
	var args []any
	var updates []string
	var pks []string

	for _, m := range s.mappings {
		if m.SourceField == "" {
			continue
		}
		val := evaluator.GetMsgValByPath(msg, m.SourceField)

		if m.IsIdentity && (val == nil || val == "" || val == 0) {
			continue
		}

		q, err := qcol(m.TargetColumn)
		if err != nil {
			return err
		}
		cols = append(cols, q)
		selectCols = append(selectCols, "? AS "+q)
		args = append(args, val)

		if m.IsPrimaryKey {
			pks = append(pks, "target."+q+" = source."+q)
		} else {
			updates = append(updates, "target."+q+" = source."+q)
		}
	}

	if len(pks) == 0 {
		placeholders := make([]string, len(cols))
		for i := range placeholders {
			placeholders[i] = "?"
		}
		query := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)",
			table, strings.Join(cols, ", "), strings.Join(placeholders, ", "))
		res, err := tx.ExecContext(ctx, query, args...)
		sqlutil.RecordResult(ctx, res)
		return err
	}

	targetCols := strings.Join(cols, ", ")
	sourceCols := strings.Join(cols, ", source.")
	query := fmt.Sprintf(`
        MERGE INTO %s AS target
        USING (SELECT %s) AS source
        ON %s
        WHEN MATCHED THEN UPDATE SET %s
        WHEN NOT MATCHED THEN INSERT (%s) VALUES (source.%s)
    `, table, strings.Join(selectCols, ", "), strings.Join(pks, " AND "),
		strings.Join(updates, ", "), targetCols, sourceCols)

	res, err := tx.ExecContext(ctx, query, args...)
	sqlutil.RecordResult(ctx, res)
	return err
}

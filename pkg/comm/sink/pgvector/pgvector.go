// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package pgvector

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/gsoultan/caduceus"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/infra/evaluator"
	"github.com/gsoultan/hermod/pkg/infra/pgxutil"
	"github.com/gsoultan/hermod/pkg/infra/sqlutil"
)

func init() {
	// Register will be handled in a factory or explicitly in main.go
}

// Sink implements the hermod.Sink interface for pgvector.
type Sink struct {
	pool             *caduceus.Pool
	connString       string
	table            string
	vectorColumn     string
	idColumn         string
	metadataColumn   string
	mappings         []sqlutil.ColumnMapping
	useExistingTable bool
	deleteStrategy   string
	softDeleteColumn string
	softDeleteValue  string
	verifiedTables   sync.Map
	mu               sync.Mutex
}

func NewSink(connString, table, vectorCol, idCol, metadataCol string, mappings []sqlutil.ColumnMapping, useExistingTable bool, deleteStrategy string, softDeleteColumn string, softDeleteValue string) *Sink {
	return &Sink{
		connString:       connString,
		table:            table,
		vectorColumn:     vectorCol,
		idColumn:         idCol,
		metadataColumn:   metadataCol,
		mappings:         mappings,
		useExistingTable: useExistingTable,
		deleteStrategy:   deleteStrategy,
		softDeleteColumn: softDeleteColumn,
		softDeleteValue:  softDeleteValue,
	}
}

// ident quotes an identifier, rejecting one that cannot be quoted safely.
//
// SECURITY.md states the rule these statements were breaking: identifiers
// cannot be bound as parameters, so they go through sqlutil.QuoteIdent rather
// than into a format string. The mapped path already did this; the unmapped
// path and the table bootstrap did not, so an ordinary reserved word or
// mixed-case name — "order", "Embedding" — produced a syntax error instead of a
// column, and a hostile one produced whatever it liked.
func ident(name string) (string, error) {
	return sqlutil.QuoteIdent("pgx", name)
}

func (s *Sink) Write(ctx context.Context, msg hermod.Message) error {
	return s.WriteBatch(ctx, []hermod.Message{msg})
}

func (s *Sink) WriteBatch(ctx context.Context, msgs []hermod.Message) error {
	if len(msgs) == 0 {
		return nil
	}
	s.mu.Lock()
	initialised := s.pool != nil
	s.mu.Unlock()
	if !initialised {
		if err := s.init(ctx); err != nil {
			return err
		}
	}

	// Ensure table exists
	if err := s.ensureTable(ctx, s.table); err != nil {
		return fmt.Errorf("ensure table %s: %w", s.table, err)
	}

	for _, msg := range msgs {
		if msg == nil {
			continue
		}

		op := msg.Operation()
		if op == "" {
			op = hermod.OpCreate
		}

		if op == hermod.OpDelete {
			if s.deleteStrategy == "ignore" {
				continue
			}
			if len(s.mappings) > 0 {
				if err := s.deleteMapped(ctx, msg); err != nil {
					return err
				}
			} else {
				idCol := "id"
				if s.idColumn != "" {
					idCol = s.idColumn
				}
				qTable, err := ident(s.table)
				if err != nil {
					return fmt.Errorf("invalid table name %q: %w", s.table, err)
				}
				qID, err := ident(idCol)
				if err != nil {
					return fmt.Errorf("invalid id column %q: %w", idCol, err)
				}
				query := fmt.Sprintf("DELETE FROM %s WHERE %s = $1", qTable, qID)
				var tag caduceus.CommandTag
				tag, err = s.pool.Exec(ctx, query, msg.ID())
				hermod.AnswerTo(ctx).Add("rows_affected", tag.RowsAffected())
				if err != nil {
					return fmt.Errorf("pgvector delete error: %w", err)
				}
			}
			continue
		}

		if len(s.mappings) > 0 {
			if err := s.upsertMapped(ctx, msg); err != nil {
				return err
			}
			continue
		}

		data := msg.Data()
		if data == nil {
			_ = json.Unmarshal(msg.Payload(), &data)
		}
		vector, ok := data[s.vectorColumn]
		if !ok {
			return fmt.Errorf("vector column %s not found in message", s.vectorColumn)
		}

		// Convert vector to postgres format [1,2,3]
		vectorStr := formatVector(vector)
		if vectorStr == "" {
			return fmt.Errorf("invalid vector format for column %s", s.vectorColumn)
		}

		id := msg.ID()
		if s.idColumn != "" {
			if val, ok := data[s.idColumn]; ok {
				id = fmt.Sprintf("%v", val)
			}
		}

		// idColumn is defaulted here as it is on the delete path above. It was
		// not, so an unset id column produced "INSERT INTO t (, embedding" —
		// a syntax error on insert while delete worked perfectly well.
		insertIDCol := s.idColumn
		if insertIDCol == "" {
			insertIDCol = "id"
		}
		qTable, err := ident(s.table)
		if err != nil {
			return fmt.Errorf("invalid table name %q: %w", s.table, err)
		}
		qID, err := ident(insertIDCol)
		if err != nil {
			return fmt.Errorf("invalid id column %q: %w", insertIDCol, err)
		}
		qVec, err := ident(s.vectorColumn)
		if err != nil {
			return fmt.Errorf("invalid vector column %q: %w", s.vectorColumn, err)
		}

		query := fmt.Sprintf("INSERT INTO %s (%s, %s", qTable, qID, qVec)
		placeholders := "$1, $2"
		args := []any{id, vectorStr}

		var qMeta string
		if s.metadataColumn != "" {
			qMeta, err = ident(s.metadataColumn)
			if err != nil {
				return fmt.Errorf("invalid metadata column %q: %w", s.metadataColumn, err)
			}
			query += ", " + qMeta
			placeholders += ", $3"
			args = append(args, data) // Use full data as metadata
		}
		query += fmt.Sprintf(") VALUES (%s) ON CONFLICT (%s) DO UPDATE SET %s = $2", placeholders, qID, qVec)
		if s.metadataColumn != "" {
			query += fmt.Sprintf(", %s = $3", qMeta)
		}

		tag, err := s.pool.Exec(ctx, query, args...)
		hermod.AnswerTo(ctx).Add("rows_affected", tag.RowsAffected())
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Sink) init(ctx context.Context) error {
	s.mu.Lock()
	if s.pool != nil {
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()

	poolCfg, _, err := pgxutil.ParsePoolConfig(s.connString)
	if err != nil {
		return fmt.Errorf("failed to parse pgvector connection string: %w", err)
	}
	pool, err := caduceus.NewPoolConfig(ctx, poolCfg)
	if err != nil {
		return err
	}

	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pool != nil {
		pool.Close()
		return nil
	}
	s.pool = pool
	return nil
}

func (s *Sink) upsertMapped(ctx context.Context, msg hermod.Message) error {
	data := msg.Data()
	if data == nil {
		_ = json.Unmarshal(msg.Payload(), &data)
	}

	var cols []string
	var placeholders []string
	var args []any
	var updateParts []string
	var pkCol string

	for _, m := range s.mappings {
		if m.SourceField == "" {
			continue
		}
		val := evaluator.GetMsgValByPath(msg, m.SourceField)

		if m.IsIdentity && (val == nil || val == "" || val == 0) {
			continue
		}

		// Special handling for vector column in mappings
		if strings.EqualFold(m.TargetColumn, s.vectorColumn) || strings.Contains(strings.ToLower(m.DataType), "vector") {
			val = formatVector(val)
		}

		quoted, _ := sqlutil.QuoteIdent("pgx", m.TargetColumn)
		cols = append(cols, quoted)
		placeholder := fmt.Sprintf("$%d", len(args)+1)
		placeholders = append(placeholders, placeholder)
		args = append(args, val)

		if m.IsPrimaryKey {
			pkCol = quoted
		} else {
			updateParts = append(updateParts, fmt.Sprintf("%s = %s", quoted, placeholder))
		}
	}

	if pkCol == "" {
		pkCol = cols[0] // Fallback
	}

	query := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s) ON CONFLICT (%s) DO UPDATE SET %s",
		s.table, strings.Join(cols, ", "), strings.Join(placeholders, ", "), pkCol, strings.Join(updateParts, ", "))

	tag, err := s.pool.Exec(ctx, query, args...)
	hermod.AnswerTo(ctx).Add("rows_affected", tag.RowsAffected())
	return err
}

func (s *Sink) deleteMapped(ctx context.Context, msg hermod.Message) error {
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
			qCol, _ := sqlutil.QuoteIdent("pgx", m.TargetColumn)
			pks = append(pks, fmt.Sprintf("%s = $%d", qCol, len(args)+1))
			args = append(args, val)
		}
	}

	if len(pks) == 0 {
		idCol := "id"
		if s.idColumn != "" {
			idCol = s.idColumn
		}
		query := fmt.Sprintf("DELETE FROM %s WHERE %s = $1", s.table, idCol)
		tag, err := s.pool.Exec(ctx, query, msg.ID())
		hermod.AnswerTo(ctx).Add("rows_affected", tag.RowsAffected())
		return err
	}

	if s.deleteStrategy == "soft_delete" && s.softDeleteColumn != "" {
		qCol, _ := sqlutil.QuoteIdent("pgx", s.softDeleteColumn)
		query := fmt.Sprintf("UPDATE %s SET %s = $%d WHERE %s",
			s.table, qCol, len(args)+1, strings.Join(pks, " AND "))
		args = append(args, s.softDeleteValue)
		tag, err := s.pool.Exec(ctx, query, args...)
		hermod.AnswerTo(ctx).Add("rows_affected", tag.RowsAffected())
		return err
	}

	query := fmt.Sprintf("DELETE FROM %s WHERE %s", s.table, strings.Join(pks, " AND "))
	tag, err := s.pool.Exec(ctx, query, args...)
	hermod.AnswerTo(ctx).Add("rows_affected", tag.RowsAffected())
	return err
}

func (s *Sink) ensureTable(ctx context.Context, table string) error {
	if _, ok := s.verifiedTables.Load(table); ok {
		return nil
	}

	if s.useExistingTable {
		s.verifiedTables.Store(table, true)
		return nil
	}

	// Create table logic similar to PostgresSink but with vector support
	var query string
	if len(s.mappings) > 0 {
		var cols []string
		for _, m := range s.mappings {
			dataType := m.DataType
			if dataType == "" {
				dataType = "TEXT"
			}
			quoted, _ := sqlutil.QuoteIdent("pgx", m.TargetColumn)
			colDef := fmt.Sprintf("%s %s", quoted, dataType)
			if m.IsIdentity {
				if strings.ToUpper(dataType) == "UUID" {
					colDef += " DEFAULT gen_random_uuid()"
				} else if strings.Contains(strings.ToUpper(dataType), "INT") {
					if strings.Contains(strings.ToUpper(dataType), "BIG") {
						dataType = "BIGSERIAL"
					} else {
						dataType = "SERIAL"
					}
					colDef = fmt.Sprintf("%s %s", quoted, dataType)
				}
			}
			if m.IsPrimaryKey {
				colDef += " PRIMARY KEY"
			} else if !m.IsNullable {
				colDef += " NOT NULL"
			}
			cols = append(cols, colDef)
		}
		qTable, err := ident(table)
		if err != nil {
			return fmt.Errorf("invalid table name %q: %w", table, err)
		}
		query = fmt.Sprintf("CREATE TABLE IF NOT EXISTS %s (%s)", qTable, strings.Join(cols, ", "))
	} else {
		// Default schema
		idCol := "id"
		if s.idColumn != "" {
			idCol = s.idColumn
		}
		vecCol := "embedding"
		if s.vectorColumn != "" {
			vecCol = s.vectorColumn
		}
		metaCol := "metadata"
		if s.metadataColumn != "" {
			metaCol = s.metadataColumn
		}
		qTable, err := ident(table)
		if err != nil {
			return fmt.Errorf("invalid table name %q: %w", table, err)
		}
		qID, err := ident(idCol)
		if err != nil {
			return fmt.Errorf("invalid id column %q: %w", idCol, err)
		}
		qVec, err := ident(vecCol)
		if err != nil {
			return fmt.Errorf("invalid vector column %q: %w", vecCol, err)
		}
		qMeta, err := ident(metaCol)
		if err != nil {
			return fmt.Errorf("invalid metadata column %q: %w", metaCol, err)
		}
		query = fmt.Sprintf("CREATE TABLE IF NOT EXISTS %s (%s TEXT PRIMARY KEY, %s vector, %s JSONB)",
			qTable, qID, qVec, qMeta)
	}

	// Ensure pgvector extension exists
	_, _ = s.pool.Exec(ctx, "CREATE EXTENSION IF NOT EXISTS vector")

	_, err := s.pool.Exec(ctx, query)
	if err == nil {
		s.verifiedTables.Store(table, true)
	}
	return err
}

func (s *Sink) DiscoverColumns(ctx context.Context, table string) ([]hermod.ColumnInfo, error) {
	if s.pool == nil {
		if err := s.init(ctx); err != nil {
			return nil, err
		}
	}

	query := `
		SELECT column_name, data_type, is_nullable = 'YES', 
		       EXISTS (
		           SELECT 1 FROM information_schema.key_column_usage kcu
		           JOIN information_schema.table_constraints tc ON kcu.constraint_name = tc.constraint_name
		           WHERE kcu.table_name = $1 AND tc.constraint_type = 'PRIMARY KEY' AND kcu.column_name = columns.column_name
		       ) as is_pk,
		       column_default
		FROM information_schema.columns
		WHERE table_name = $1 OR table_schema || '.' || table_name = $1
		ORDER BY ordinal_position`

	rows, err := s.pool.Query(ctx, query, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var columns []hermod.ColumnInfo
	for rows.Next() {
		var col hermod.ColumnInfo
		var def *string
		if err := rows.Scan(&col.Name, &col.Type, &col.IsNullable, &col.IsPK, &def); err != nil {
			return nil, err
		}
		if def != nil {
			col.Default = *def
			col.IsIdentity = strings.Contains(strings.ToLower(*def), "nextval")
		}
		columns = append(columns, col)
	}
	return columns, nil
}

func (s *Sink) Ping(ctx context.Context) error {
	s.mu.Lock()
	pool := s.pool
	s.mu.Unlock()
	if pool == nil {
		if err := s.init(ctx); err != nil {
			return err
		}
		s.mu.Lock()
		pool = s.pool
		s.mu.Unlock()
	}
	return pool.Ping(ctx)
}

func (s *Sink) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pool != nil {
		s.pool.Close()
		s.pool = nil
	}
	return nil
}

func formatVector(v any) string {
	switch val := v.(type) {
	case []float32:
		return formatFloat32(val)
	case []float64:
		return formatFloat64(val)
	case []any:
		var parts []string
		for _, x := range val {
			parts = append(parts, fmt.Sprintf("%v", x))
		}
		return "[" + strings.Join(parts, ",") + "]"
	default:
		return ""
	}
}

func formatFloat32(v []float32) string {
	var parts []string
	for _, x := range v {
		parts = append(parts, fmt.Sprintf("%g", x))
	}
	return "[" + strings.Join(parts, ",") + "]"
}

func formatFloat64(v []float64) string {
	var parts []string
	for _, x := range v {
		parts = append(parts, fmt.Sprintf("%g", x))
	}
	return "[" + strings.Join(parts, ",") + "]"
}

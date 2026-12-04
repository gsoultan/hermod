// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package mariadb

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/message"
	sourcebuf "github.com/gsoultan/hermod/pkg/comm/source"
	// Registers the "mysql" database/sql driver.
	_ "github.com/gsoultan/hermod/pkg/infra/mysqldriver"
	"github.com/gsoultan/hermod/pkg/infra/sqlutil"
)

// MariaDBSource implements the hermod.Source interface for MariaDB.
// It uses polling as a baseline and can be extended for binlog CDC.
type MariaDBSource struct {
	connString   string
	useCDC       bool
	tables       []string
	idField      string
	pollInterval time.Duration
	db           *sql.DB
	mu           sync.Mutex
	logger       hermod.Logger
	lastIDs      map[string]any
	// pendingIDs is the furthest row handed to a caller, acknowledged or
	// not. It keeps a running poll moving forward; only lastIDs is persisted.
	pendingIDs map[string]any
	msgChan    chan hermod.Message
}

func NewMariaDBSource(connString string, tables []string, idField string, pollInterval time.Duration, useCDC bool) *MariaDBSource {
	if pollInterval <= 0 {
		pollInterval = 5 * time.Second
	}
	return &MariaDBSource{
		connString:   connString,
		tables:       tables,
		idField:      idField,
		pollInterval: pollInterval,
		useCDC:       useCDC,
		lastIDs:      make(map[string]any),
		pendingIDs:   make(map[string]any),
		msgChan:      make(chan hermod.Message, sourcebuf.DefaultSourceBuffer),
	}
}

func (m *MariaDBSource) SetLogger(logger hermod.Logger) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.logger = logger
}

func (m *MariaDBSource) log(level, msg string, keysAndValues ...any) {
	m.mu.Lock()
	logger := m.logger
	m.mu.Unlock()

	if logger == nil {
		if len(keysAndValues) > 0 {
			log.Printf("[%s] %s %v", level, msg, keysAndValues)
		} else {
			log.Printf("[%s] %s", level, msg)
		}
		return
	}

	switch level {
	case "DEBUG":
		logger.Debug(msg, keysAndValues...)
	case "INFO":
		logger.Info(msg, keysAndValues...)
	case "WARN":
		logger.Warn(msg, keysAndValues...)
	case "ERROR":
		logger.Error(msg, keysAndValues...)
	}
}

func (m *MariaDBSource) init(ctx context.Context) error {
	m.mu.Lock()
	if m.db != nil {
		m.mu.Unlock()
		return nil
	}
	m.mu.Unlock()

	db, err := sql.Open("mysql", m.connString)
	if err != nil {
		return fmt.Errorf("failed to connect to mariadb: %w", err)
	}

	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.db != nil {
		db.Close()
		return nil
	}
	m.db = db
	return nil
}

func (m *MariaDBSource) Read(ctx context.Context) (hermod.Message, error) {
	if err := m.init(ctx); err != nil {
		return nil, err
	}

	if !m.useCDC {
		select {
		case msg := <-m.msgChan:
			return msg, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}

	// Polling-based CDC for MariaDB
	for {
		select {
		case msg := <-m.msgChan:
			return msg, nil
		default:
		}

		for _, table := range m.tables {
			m.mu.Lock()
			// Poll from the furthest row handed out, acknowledged or not, so a

			// single process does not re-read what it is already carrying. The

			// *persisted* cursor is lastIDs, moved only by Ack.

			lastID := m.pendingIDs[table]

			if lastID == nil {

				lastID = m.lastIDs[table]

			}
			m.mu.Unlock()

			var query string
			var args []any
			var err error

			if lastID != nil && m.idField != "" {
				query, err = sqlutil.BuildIncrementalQuery("mariadb", table, m.idField)
				if err != nil {
					return nil, err
				}
				args = append(args, lastID)
			} else {
				query, err = sqlutil.BuildFirstRowQuery("mariadb", table)
				if err != nil {
					return nil, err
				}
			}

			rows, err := m.db.QueryContext(ctx, query, args...)
			if err != nil {
				return nil, fmt.Errorf("mariadb poll error: %w", err)
			}

			if rows.Next() {
				cols, _ := rows.Columns()
				typeNames := sqlutil.ColumnTypeNames(rows)
				values := make([]any, len(cols))
				ptr := make([]any, len(cols))
				for i := range values {
					ptr[i] = &values[i]
				}

				if err := rows.Scan(ptr...); err != nil {
					rows.Close()
					return nil, err
				}
				rows.Close()

				record := sqlutil.RecordFromValues(cols, typeNames, values)
				currentID := record[m.idField]

				if currentID != nil {
					m.mu.Lock()
					m.pendingIDs[table] = currentID
					m.mu.Unlock()
				}

				afterJSON, _ := json.Marshal(message.SanitizeMap(record))
				msg := message.AcquireMessage()
				msg.SetID(fmt.Sprintf("mariadb-%s-%v", table, currentID))
				msg.SetOperation(hermod.OpCreate)
				msg.SetTable(table)
				msg.SetAfter(afterJSON)
				msg.SetMetadata("source", "mariadb")
				if currentID != nil {
					msg.SetMetadata(watermarkKey, fmt.Sprintf("%v", currentID))
					msg.SetMetadata(watermarkTableKey, table)
				}

				return msg, nil
			}
			if err := rows.Err(); err != nil {
				rows.Close()
				return nil, fmt.Errorf("mariadb poll error: %w", err)
			}
			rows.Close()
		}

		select {
		case msg := <-m.msgChan:
			return msg, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(m.pollInterval):
			// Continue loop
		}
	}
}

func (m *MariaDBSource) Snapshot(ctx context.Context, tables ...string) error {
	if err := m.init(ctx); err != nil {
		return err
	}

	targetTables := tables
	if len(targetTables) == 0 {
		targetTables = m.tables
	}

	if len(targetTables) == 0 {
		var err error
		targetTables, err = m.DiscoverTables(ctx)
		if err != nil {
			return err
		}
	}

	for _, table := range targetTables {
		if err := m.snapshotTable(ctx, table); err != nil {
			return err
		}
	}
	return nil
}

func (m *MariaDBSource) snapshotTable(ctx context.Context, table string) error {
	quoted, err := sqlutil.QuoteIdent("mysql", table)
	if err != nil {
		return fmt.Errorf("invalid table name %q: %w", table, err)
	}

	rows, err := m.db.QueryContext(ctx, "SELECT * FROM "+quoted)
	if err != nil {
		return fmt.Errorf("failed to query table %q: %w", table, err)
	}
	defer rows.Close()

	columns, err := rows.Columns()
	if err != nil {
		return err
	}
	typeNames := sqlutil.ColumnTypeNames(rows)

	for rows.Next() {
		values := make([]any, len(columns))
		valuePtrs := make([]any, len(columns))
		for i := range values {
			valuePtrs[i] = &values[i]
		}

		if err := rows.Scan(valuePtrs...); err != nil {
			return err
		}

		record := sqlutil.RecordFromValues(columns, typeNames, values)

		afterJSON, _ := json.Marshal(message.SanitizeMap(record))

		msg := message.AcquireMessage()
		msg.SetID(fmt.Sprintf("snapshot-%s-%d", table, time.Now().UnixNano()))
		msg.SetOperation(hermod.OpSnapshot)
		msg.SetTable(table)
		msg.SetAfter(afterJSON)
		msg.SetMetadata("source", "mariadb")
		msg.SetMetadata("snapshot", "true")

		select {
		case m.msgChan <- msg:
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	return rows.Err()
}

func (m *MariaDBSource) GetState() map[string]string {
	m.mu.Lock()
	defer m.mu.Unlock()

	state := make(map[string]string)
	for table, id := range m.lastIDs {
		state["last_id:"+table] = fmt.Sprintf("%v", id)
	}
	return state
}

func (m *MariaDBSource) SetState(state map[string]string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	for k, v := range state {
		if after, ok := strings.CutPrefix(k, "last_id:"); ok {
			table := after
			m.lastIDs[table] = v
		}
	}
}

// watermarkKey and watermarkTableKey carry the row's incremental value and
// the table it came from, so an Ack can move the cursor without the source
// having to guess which read it belonged to.
const (
	watermarkKey      = "mariadb_last_id"
	watermarkTableKey = "mariadb_table"
)

// Ack moves the persisted cursor to the acknowledged row. It must not move on
// read: GetState is the engine's persistence contract, so a cursor advanced
// when a row is handed out is already past rows still in flight, and a crash
// before the sinks wrote them erases them from the resume.
func (m *MariaDBSource) Ack(ctx context.Context, msg hermod.Message) error {
	// The conformance suite feeds every source a nil ack, because a worker
	// goroutine dereferencing one takes the engine down.
	if msg == nil {
		return nil
	}
	md := msg.Metadata()
	id, table := md[watermarkKey], md[watermarkTableKey]
	if id == "" || table == "" {
		return nil
	}
	m.mu.Lock()
	m.lastIDs[table] = id
	m.mu.Unlock()
	return nil
}

func (m *MariaDBSource) Ping(ctx context.Context) error {
	if err := m.init(ctx); err != nil {
		return err
	}

	m.mu.Lock()
	db := m.db
	m.mu.Unlock()
	if db == nil {
		return fmt.Errorf("mariadb connection not initialized")
	}

	return db.PingContext(ctx)
}

func (m *MariaDBSource) Close() error {
	m.log("INFO", "Closing MariaDBSource")
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.db != nil {
		err := m.db.Close()
		m.db = nil
		return err
	}
	return nil
}

func (m *MariaDBSource) DiscoverDatabases(ctx context.Context) ([]string, error) {
	if err := m.init(ctx); err != nil {
		return nil, err
	}

	m.mu.Lock()
	db := m.db
	m.mu.Unlock()
	if db == nil {
		return nil, fmt.Errorf("mariadb connection not initialized")
	}

	rows, err := db.QueryContext(ctx, "SHOW DATABASES")
	if err != nil {
		return nil, fmt.Errorf("failed to query databases: %w", err)
	}
	defer rows.Close()

	var databases []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		databases = append(databases, name)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return databases, nil
}

func (m *MariaDBSource) DiscoverTables(ctx context.Context) ([]string, error) {
	if err := m.init(ctx); err != nil {
		return nil, err
	}

	m.mu.Lock()
	db := m.db
	m.mu.Unlock()
	if db == nil {
		return nil, fmt.Errorf("mariadb connection not initialized")
	}

	rows, err := db.QueryContext(ctx, "SHOW TABLES")
	if err != nil {
		return nil, fmt.Errorf("failed to query tables: %w", err)
	}
	defer rows.Close()

	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		tables = append(tables, name)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return tables, nil
}

func (m *MariaDBSource) Sample(ctx context.Context, table string) (hermod.Message, error) {
	if err := m.init(ctx); err != nil {
		return nil, err
	}

	m.mu.Lock()
	db := m.db
	m.mu.Unlock()
	if db == nil {
		return nil, fmt.Errorf("mariadb connection not initialized")
	}

	quoted, err := sqlutil.QuoteIdent("mysql", table)
	if err != nil {
		return nil, fmt.Errorf("invalid table name: %w", err)
	}
	rows, err := db.QueryContext(ctx, fmt.Sprintf("SELECT * FROM %s LIMIT 1", quoted))
	if err != nil {
		return nil, fmt.Errorf("failed to query sample record: %w", err)
	}
	defer rows.Close()

	if !rows.Next() {
		return nil, fmt.Errorf("no records found in table %s", table)
	}

	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}

	columns := make([]any, len(cols))
	columnPointers := make([]any, len(cols))
	for i := range columns {
		columnPointers[i] = &columns[i]
	}

	if err := rows.Scan(columnPointers...); err != nil {
		return nil, err
	}

	record := sqlutil.RecordFromValues(cols, sqlutil.ColumnTypeNames(rows), columns)

	afterJSON, _ := json.Marshal(message.SanitizeMap(record))

	msg := message.AcquireMessage()
	msg.SetID(fmt.Sprintf("sample-%s-%d", table, time.Now().Unix()))
	msg.SetOperation(hermod.OpSnapshot)
	msg.SetTable(table)
	msg.SetAfter(afterJSON)
	msg.SetMetadata("source", "mariadb")
	msg.SetMetadata("sample", "true")

	return msg, nil
}

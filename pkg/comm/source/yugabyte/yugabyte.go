// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package yugabyte

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/gsoultan/caduceus"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/message"
	sourcebuf "github.com/gsoultan/hermod/pkg/comm/source"
	"github.com/gsoultan/hermod/pkg/infra/pgxutil"
	"github.com/gsoultan/hermod/pkg/infra/sqlutil"
)

// YugabyteSource implements the hermod.Source interface for YugabyteDB.
// Since YugabyteDB is PostgreSQL-compatible, it uses caduceus.
type YugabyteSource struct {
	connString   string
	useCDC       bool
	tables       []string
	idField      string
	pollInterval time.Duration
	conn         *caduceus.Conn
	mu           sync.Mutex
	logger       hermod.Logger
	lastIDs      map[string]any
	// pendingIDs is the furthest row handed to a caller, acknowledged or
	// not. It keeps a running poll moving forward; only lastIDs is persisted.
	pendingIDs map[string]any
	msgChan    chan hermod.Message
}

func NewYugabyteSource(connString string, tables []string, idField string, pollInterval time.Duration, useCDC bool) *YugabyteSource {
	if pollInterval <= 0 {
		pollInterval = 5 * time.Second
	}
	return &YugabyteSource{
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

func (y *YugabyteSource) SetLogger(logger hermod.Logger) {
	y.mu.Lock()
	defer y.mu.Unlock()
	y.logger = logger
}

func (y *YugabyteSource) log(level, msg string, keysAndValues ...any) {
	y.mu.Lock()
	logger := y.logger
	y.mu.Unlock()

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

func (y *YugabyteSource) init(ctx context.Context) error {
	y.mu.Lock()
	if y.conn != nil && !y.conn.IsClosed() {
		y.mu.Unlock()
		return nil
	}
	y.mu.Unlock()

	// NormalizeSSLMode: a stored "sslmode=disabled" means disable, which
	// caduceus would otherwise refuse to parse.
	conn, err := caduceus.Connect(ctx, pgxutil.NormalizeSSLMode(y.connString), caduceus.Options{})
	if err != nil {
		return fmt.Errorf("failed to connect to yugabyte: %w", err)
	}

	y.mu.Lock()
	defer y.mu.Unlock()
	if y.conn != nil && !y.conn.IsClosed() {
		_ = conn.Close(ctx)
		return nil
	}
	y.conn = conn
	return nil
}

func (y *YugabyteSource) Read(ctx context.Context) (hermod.Message, error) {
	if err := y.init(ctx); err != nil {
		return nil, err
	}

	if !y.useCDC {
		select {
		case msg := <-y.msgChan:
			return msg, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}

	for {
		select {
		case msg := <-y.msgChan:
			return msg, nil
		default:
		}

		for _, table := range y.tables {
			y.mu.Lock()
			// Poll from the furthest row handed out, acknowledged or not, so a

			// single process does not re-read what it is already carrying. The

			// *persisted* cursor is lastIDs, moved only by Ack.

			lastID := y.pendingIDs[table]

			if lastID == nil {

				lastID = y.lastIDs[table]

			}
			y.mu.Unlock()

			var query string
			var args []any
			var err error

			if lastID != nil && y.idField != "" {
				query, err = sqlutil.BuildIncrementalQuery("yugabyte", table, y.idField)
				if err != nil {
					return nil, err
				}
				args = append(args, lastID)
			} else {
				query, err = sqlutil.BuildFirstRowQuery("yugabyte", table)
				if err != nil {
					return nil, err
				}
			}

			rows, err := y.conn.Query(ctx, query, args...)
			if err != nil {
				return nil, fmt.Errorf("yugabyte poll error: %w", err)
			}

			if rows.Next() {
				fields := rows.Fields()
				values, err := sqlutil.DecodePGRow(fields, rows.RawValues())
				if err != nil {
					rows.Close()
					return nil, err
				}
				rows.Close()

				record := make(map[string]any)
				var currentID any
				for i, field := range fields {
					val := values[i]
					record[field.Name] = val
					if field.Name == y.idField {
						currentID = val
					}
				}

				if currentID != nil {
					y.mu.Lock()
					y.pendingIDs[table] = currentID
					y.mu.Unlock()
				}

				afterJSON, _ := json.Marshal(message.SanitizeMap(record))
				msg := message.AcquireMessage()
				msg.SetID(fmt.Sprintf("yugabyte-%s-%v", table, currentID))
				msg.SetOperation(hermod.OpCreate)
				msg.SetTable(table)
				msg.SetAfter(afterJSON)
				msg.SetMetadata("source", "yugabyte")
				if currentID != nil {
					msg.SetMetadata(watermarkKey, fmt.Sprintf("%v", currentID))
					msg.SetMetadata(watermarkTableKey, table)
				}

				return msg, nil
			}
			rows.Close()
		}

		select {
		case msg := <-y.msgChan:
			return msg, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(y.pollInterval):
		}
	}
}

func (y *YugabyteSource) Snapshot(ctx context.Context, tables ...string) error {
	if err := y.init(ctx); err != nil {
		return err
	}

	targetTables := tables
	if len(targetTables) == 0 {
		targetTables = y.tables
	}

	if len(targetTables) == 0 {
		var err error
		targetTables, err = y.DiscoverTables(ctx)
		if err != nil {
			return err
		}
	}

	for _, table := range targetTables {
		if err := y.snapshotTable(ctx, table); err != nil {
			return err
		}
	}
	return nil
}

func (y *YugabyteSource) snapshotTable(ctx context.Context, table string) error {
	quoted, err := sqlutil.QuoteIdent("pgx", table)
	if err != nil {
		return fmt.Errorf("invalid table name %q: %w", table, err)
	}

	rows, err := y.conn.Query(ctx, "SELECT * FROM "+quoted)
	if err != nil {
		return fmt.Errorf("failed to query table %q: %w", table, err)
	}
	defer rows.Close()

	for rows.Next() {
		fields := rows.Fields()
		values, err := sqlutil.DecodePGRow(fields, rows.RawValues())
		if err != nil {
			return fmt.Errorf("failed to get values: %w", err)
		}

		record := make(map[string]any)
		for i, field := range fields {
			record[field.Name] = values[i]
		}

		afterJSON, _ := json.Marshal(message.SanitizeMap(record))

		msg := message.AcquireMessage()
		msg.SetID(fmt.Sprintf("snapshot-%s-%d", table, time.Now().UnixNano()))
		msg.SetOperation(hermod.OpSnapshot)
		msg.SetTable(table)
		msg.SetAfter(afterJSON)
		msg.SetMetadata("source", "yugabyte")
		msg.SetMetadata("snapshot", "true")

		select {
		case y.msgChan <- msg:
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	return rows.Err()
}

func (y *YugabyteSource) GetState() map[string]string {
	y.mu.Lock()
	defer y.mu.Unlock()

	state := make(map[string]string)
	for table, id := range y.lastIDs {
		state["last_id:"+table] = fmt.Sprintf("%v", id)
	}
	return state
}

func (y *YugabyteSource) SetState(state map[string]string) {
	y.mu.Lock()
	defer y.mu.Unlock()

	for k, v := range state {
		if after, ok := strings.CutPrefix(k, "last_id:"); ok {
			table := after
			y.lastIDs[table] = v
		}
	}
}

// watermarkKey and watermarkTableKey carry the row's incremental value and
// the table it came from, so an Ack can move the cursor without the source
// having to guess which read it belonged to.
const (
	watermarkKey      = "yugabyte_last_id"
	watermarkTableKey = "yugabyte_table"
)

// Ack moves the persisted cursor to the acknowledged row. It must not move on
// read: GetState is the engine's persistence contract, so a cursor advanced
// when a row is handed out is already past rows still in flight, and a crash
// before the sinks wrote them erases them from the resume.
func (y *YugabyteSource) Ack(ctx context.Context, msg hermod.Message) error {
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
	y.mu.Lock()
	y.lastIDs[table] = id
	y.mu.Unlock()
	return nil
}

func (y *YugabyteSource) Ping(ctx context.Context) error {
	if err := y.init(ctx); err != nil {
		return err
	}

	y.mu.Lock()
	conn := y.conn
	y.mu.Unlock()
	if conn == nil {
		return fmt.Errorf("yugabyte connection not initialized")
	}

	return conn.Ping(ctx)
}

func (y *YugabyteSource) Close() error {
	y.log("INFO", "Closing YugabyteSource")
	y.mu.Lock()
	defer y.mu.Unlock()

	if y.conn != nil {
		err := y.conn.Close(context.Background())
		y.conn = nil
		return err
	}
	return nil
}

func (y *YugabyteSource) DiscoverDatabases(ctx context.Context) ([]string, error) {
	if err := y.init(ctx); err != nil {
		return nil, err
	}

	y.mu.Lock()
	conn := y.conn
	y.mu.Unlock()
	if conn == nil {
		return nil, fmt.Errorf("yugabyte connection not initialized")
	}

	rows, err := conn.Query(ctx, "SELECT datname FROM pg_database WHERE datistemplate = false")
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
	return databases, nil
}

func (y *YugabyteSource) DiscoverTables(ctx context.Context) ([]string, error) {
	if err := y.init(ctx); err != nil {
		return nil, err
	}

	y.mu.Lock()
	conn := y.conn
	y.mu.Unlock()
	if conn == nil {
		return nil, fmt.Errorf("yugabyte connection not initialized")
	}

	rows, err := conn.Query(ctx, "SELECT schemaname || '.' || tablename FROM pg_catalog.pg_tables WHERE schemaname NOT IN ('pg_catalog', 'information_schema')")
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
	return tables, nil
}

func (y *YugabyteSource) Sample(ctx context.Context, table string) (hermod.Message, error) {
	if err := y.init(ctx); err != nil {
		return nil, err
	}

	y.mu.Lock()
	conn := y.conn
	y.mu.Unlock()
	if conn == nil {
		return nil, fmt.Errorf("yugabyte connection not initialized")
	}

	quoted, err := sqlutil.QuoteIdent("pgx", table)
	if err != nil {
		return nil, fmt.Errorf("invalid table name: %w", err)
	}
	rows, err := conn.Query(ctx, fmt.Sprintf("SELECT * FROM %s LIMIT 1", quoted))
	if err != nil {
		return nil, fmt.Errorf("failed to query sample record: %w", err)
	}
	defer rows.Close()

	if !rows.Next() {
		return nil, fmt.Errorf("no records found in table %s", table)
	}

	fields := rows.Fields()
	values, err := sqlutil.DecodePGRow(fields, rows.RawValues())
	if err != nil {
		return nil, err
	}

	record := make(map[string]any)
	for i, field := range fields {
		record[field.Name] = values[i]
	}

	afterJSON, _ := json.Marshal(message.SanitizeMap(record))

	msg := message.AcquireMessage()
	msg.SetID(fmt.Sprintf("sample-%s-%d", table, time.Now().Unix()))
	msg.SetOperation(hermod.OpSnapshot)
	msg.SetTable(table)
	msg.SetAfter(afterJSON)
	msg.SetMetadata("source", "yugabyte")
	msg.SetMetadata("sample", "true")

	return msg, nil
}

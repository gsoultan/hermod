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
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/internal/storage/configsecrets"
	"github.com/gsoultan/hermod/internal/storage/nodeclean"
	_ "modernc.org/sqlite"
)

type sqlStorage struct {
	db      *sql.DB
	driver  string
	queries *queryRegistry

	// traceStepsKeepsLegacyID records that message_trace_steps still carries
	// the surrogate id this version no longer writes, because the database
	// predates the narrowing and the column could not be dropped (SQLite
	// cannot drop a primary key). It is NOT NULL there, so the insert has to
	// keep supplying one. Set once during Init and read-only afterwards.
	traceStepsKeepsLegacyID bool

	// traceDedup remembers which trace payloads already have their bytes in
	// message_trace_steps, so the steps that follow store a reference. See
	// trace_payload.go for why it is a cache rather than an index, and why
	// being wrong about it only ever costs space.
	traceDedup *storage.TraceDedupCache

	// dsn is the connection string db was opened with, from WithDSN.
	dsn string

	// storm is what the tables storm generates code for run on; see storm.go.
	storm stormState
}

func NewSQLStorage(db *sql.DB, driver string, opts ...Option) storage.Storage {
	s := &sqlStorage{
		db:         db,
		driver:     driver,
		queries:    newQueryRegistry(driver),
		traceDedup: storage.NewTraceDedupCache(storage.TraceDedupCacheSize),
	}
	for _, o := range opts {
		o(s)
	}
	return s
}

// likeEscape is the escape character used with LIKE.
//
// Not a backslash, deliberately: MySQL treats a backslash as an escape inside
// string literals by default, so ESCAPE '\' is ambiguous there while meaning a
// literal backslash in PostgreSQL. An exclamation mark is ordinary text in all
// three dialects this supports.
const likeEscape = "!"

// likeContains builds a LIKE operand matching search anywhere, as text.
//
// The search text used to be concatenated straight into the pattern, so the two
// LIKE wildcards were live: searching for "%" matched every row rather than the
// rows containing a per-cent sign, and "_" matched any single character. Both
// made the search box quietly answer a different question from the one asked.
// Callers must pair this with ESCAPE.
func likeContains(search string) string {
	r := strings.NewReplacer(
		likeEscape, likeEscape+likeEscape,
		"%", likeEscape+"%",
		"_", likeEscape+"_",
	)
	return "%" + r.Replace(search) + "%"
}

// caseInsensitiveSearch builds a parenthesised "the text appears in any of
// these columns" clause, plus the one argument repeated once per column. The
// page query and the count query share the result, so they cannot answer
// differently.
//
// The case folding has to be in the SQL rather than done to the argument on the
// way in: it is the stored value that has to be folded too. LIKE compares the
// column as written, and only some engines fold it first — sqlite and MySQL do
// for ASCII, PostgreSQL does not — so the same search box returned different
// rows depending on which backend was deployed. LOWER on both sides is the one
// spelling every dialect here agrees on. It costs no index: a leading-wildcard
// LIKE could not use one anyway.
//
// Columns are named by callers from fixed literals, never from anything a user
// supplied; the search text itself is bound, and escaped by likeContains so the
// LIKE wildcards an operator types stay text.

func caseInsensitiveSearch(search string, columns ...string) (string, []any) {
	terms := make([]string, 0, len(columns))
	args := make([]any, 0, len(columns))
	pattern := likeContains(search)
	for _, col := range columns {
		terms = append(terms, "LOWER("+col+") LIKE LOWER(?) ESCAPE '!'")
		args = append(args, pattern)
	}
	return "(" + strings.Join(terms, " OR ") + ")", args
}

// prepareQuery rewrites parameter placeholders and types to match the current driver.
func (s *sqlStorage) prepareQuery(query string) string {
	q := s.preparePlaceholders(query)
	if s.driver == "pgx" || s.driver == "postgres" {
		q = strings.ReplaceAll(q, "BLOB", "BYTEA")
		q = strings.ReplaceAll(q, "REAL", "DOUBLE PRECISION")
	}
	if s.driver == "mysql" {
		q = mysqlQuoteReserved(mysqlDDL(q))
	}
	return q
}

// preparePlaceholders rewrites parameter placeholders to match the current driver.
//
// Default (sqlite, mysql, mariadb) uses '?' and is passed through unchanged.
// Postgres (pgx) requires $1, $2, ...
// SQL Server (sqlserver) commonly uses @p1, @p2, ...
// This helper keeps SQL definitions central and simple while remaining portable.
func (s *sqlStorage) preparePlaceholders(query string) string {
	switch s.driver {
	case "pgx", "postgres":
		// Replace each '?' with $n
		var b strings.Builder
		b.Grow(len(query) + 8) // small headroom
		idx := 1
		for i := 0; i < len(query); i++ {
			if query[i] == '?' {
				b.WriteByte('$')
				b.WriteString(strconv.Itoa(idx))
				idx++
				continue
			}
			b.WriteByte(query[i])
		}
		return b.String()
	case "sqlserver":
		// Replace each '?' with @pN
		var b strings.Builder
		b.Grow(len(query) + 8)
		idx := 1
		for i := 0; i < len(query); i++ {
			if query[i] == '?' {
				b.WriteString("@p")
				b.WriteString(strconv.Itoa(idx))
				idx++
				continue
			}
			b.WriteByte(query[i])
		}
		return b.String()
	default:
		return query
	}
}

// exec wraps db.ExecContext with driver-specific placeholder and type preparation.
func (s *sqlStorage) exec(ctx context.Context, query string, args ...any) (sql.Result, error) {
	q := s.prepareQuery(query)
	return s.db.ExecContext(ctx, q, args...)
}

// query wraps db.QueryContext with driver-specific placeholder and type preparation.
func (s *sqlStorage) query(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	q := s.prepareQuery(query)
	return s.db.QueryContext(ctx, q, args...)
}

// queryRow wraps db.QueryRowContext with driver-specific placeholder and type preparation.
func (s *sqlStorage) queryRow(ctx context.Context, query string, args ...any) *sql.Row {
	q := s.prepareQuery(query)
	return s.db.QueryRowContext(ctx, q, args...)
}

func (s *sqlStorage) Ping(ctx context.Context) error {
	return s.db.PingContext(ctx)
}

func (s *sqlStorage) Init(ctx context.Context) error {
	// SQLite specific optimizations
	if s.driver == "sqlite" {
		_, _ = s.db.ExecContext(ctx, "PRAGMA journal_mode=WAL")
		// Respect DSN-configured busy_timeout by default.
		// Only override if HERMOD_SQLITE_BUSY_TIMEOUT_MS is explicitly set.
		if v := os.Getenv("HERMOD_SQLITE_BUSY_TIMEOUT_MS"); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n >= 0 {
				_, _ = s.db.ExecContext(ctx, fmt.Sprintf("PRAGMA busy_timeout=%d", n))
			}
		}
		_, _ = s.db.ExecContext(ctx, "PRAGMA synchronous=NORMAL")
		_, _ = s.db.ExecContext(ctx, "PRAGMA foreign_keys=ON")
	}

	// 1. Initialize tables if they do not exist
	initQueries := []string{
		s.queries.get(QueryInitSourcesTable),
		s.queries.get(QueryInitSinksTable),
		s.queries.get(QueryInitWorkflowsTable),
		s.queries.get(QueryInitWorkflowNodeStatesTable),
		s.queries.get(QueryInitLogsTable),
		s.queries.get(QueryInitWebhookRequestsTable),
		s.queries.get(QueryInitFormSubmissionsTable),
		s.queries.get(QueryInitUsersTable),
		s.queries.get(QueryInitVHostsTable),
		s.queries.get(QueryInitVHostSecretsTable),
		s.queries.get(QueryInitMLModelsTable),
		s.queries.get(QueryInitMLScriptsTable),
		s.queries.get(QueryInitMLBlobsTable),
		s.queries.get(QueryInitMLQuotasTable),
		s.queries.get(QueryInitMLPredictionLogsTable),
		s.queries.get(QueryInitMLSchedulesTable),
		s.queries.get(QueryInitMLFeedbackTable),
		s.queries.get(QueryInitMLJobsTable),
		s.queries.get(QueryInitMLJobResultsTable),
		s.queries.get(QueryInitAIBudgetsTable),
		s.queries.get(QueryInitAISettingsTable),
		s.queries.get(QueryInitAIUsageTable),
		s.queries.get(QueryInitAgentsTable),
		s.queries.get(QueryInitDeadLettersTable),
		s.queries.get(QueryInitWorkflowErrorsTable),
		s.queries.get(QueryInitWorkersTable),
		s.queries.get(QueryInitApprovalsTable),
		s.queries.get(QueryInitSettingsTable),
		s.queries.get(QueryInitAuditLogsTable),
		s.queries.get(QueryInitSchemasTable),
		s.traceStepsDDL(),
		s.queries.get(QueryInitWorkflowVersionsTable),
		s.queries.get(QueryInitOutboxTable),
		s.queries.get(QueryInitWorkspacesTable),
		s.queries.get(QueryInitPluginsTable),
		// suspended_messages was defined in the query set but never created here,
		// so on every SQL backend it did not exist. The Wait node writes a message
		// to it and drops the message from the pipeline on the assumption it will
		// be resumed later; with no table the write failed, the error was
		// discarded, and the message was gone. A wait longer than thirty seconds
		// destroyed everything that passed through it.
		s.queries.get(QueryInitSuspendedMessagesTable),
		s.queries.get(QueryInitDashboardHistoryTable),
		s.queries.get(QueryInitMessageTracesTable),
	}

	for _, q := range initQueries {
		if q == "" {
			continue
		}
		if _, err := s.db.ExecContext(ctx, s.prepareQuery(q)); err != nil {
			return fmt.Errorf("failed to init table: %w", err)
		}
	}

	// Refuse a database a newer release already migrated, before anything is
	// altered. The statements above are all IF NOT EXISTS and so ran harmlessly;
	// what must not happen is this binary going on to read and write a schema
	// shape it does not know. See checkSchemaVersion.
	if err := s.checkSchemaVersion(ctx); err != nil {
		return err
	}

	// 2. Bring existing databases up to the schema this version expects.
	//
	// A failure here stops start-up. Running on a schema that is missing a column
	// does not avoid the problem, it relocates it: the service comes up, serves
	// traffic, and fails later on whichever query touches the missing column
	// first. Refusing to start puts the failure in front of whoever is doing the
	// upgrade, while they are still watching.
	if err := s.autoMigrate(ctx); err != nil {
		return err
	}

	// Open what storm's generated code runs on now, so a PostgreSQL store
	// built without its connection string, or one whose pool cannot
	// connect, stops start-up here rather than failing every agent call.
	if err := s.openStorm(ctx); err != nil {
		return fmt.Errorf("opening the storm tables: %w", err)
	}

	s.prepareVHostRetention(ctx)

	// Best-effort, and deliberately after autoMigrate: the columns it drops are
	// no longer in the DDL, so autoMigrate will not put them back.
	s.narrowTraceSteps(ctx)

	// A partitioned table with no partitions rejects every insert, so this runs
	// before anything can write. It is a no-op on every engine but PostgreSQL,
	// and on tables that predate partitioning being enabled.
	if err := s.ensureTracePartitions(ctx, time.Now().UTC()); err != nil {
		return fmt.Errorf("creating message_trace_steps partitions: %w", err)
	}

	// Record what was applied, now that everything succeeded. A failed migration
	// returns above and leaves the previous fingerprint in place, which is what
	// makes a half-applied schema visible instead of silent.
	//
	// Failing to write the note is not a reason to refuse to start: the schema
	// itself is correct at this point.
	_ = s.recordSchemaState(ctx)

	// Backfill vhost ids that are missing (NULL or empty). Such rows can be
	// created when a vhost is inserted directly into the database without an id,
	// which makes them impossible to edit/delete from the UI because the edit
	// route is keyed on the id. The vhost name is UNIQUE, so it is a safe and
	// stable fallback identifier. This statement is idempotent.
	_, _ = s.db.ExecContext(ctx, s.prepareQuery(
		"UPDATE vhosts SET id = name WHERE (id IS NULL OR id = '') AND name IS NOT NULL AND name <> ''"))

	// Give every row that predates created_at a value, so each list has one
	// order rather than one per engine: NULL sorts ahead of every real timestamp
	// in a PostgreSQL DESC and behind every one of them in sqlite's and MySQL's.
	// They all land on the same instant and the id breaks the tie, which is the
	// honest answer — the creation time was never recorded. Also idempotent:
	// after the first run there is nothing left matching.
	//
	// Fixed statements rather than a table name interpolated into SQL: there are
	// exactly seven, and none of them is caller-supplied.
	backfilledAt := time.Now()
	for _, q := range []string{
		"UPDATE workflows SET created_at = ? WHERE created_at IS NULL",
		"UPDATE sources SET created_at = ? WHERE created_at IS NULL",
		"UPDATE sinks SET created_at = ? WHERE created_at IS NULL",
		"UPDATE users SET created_at = ? WHERE created_at IS NULL",
		"UPDATE vhosts SET created_at = ? WHERE created_at IS NULL",
		"UPDATE workers SET created_at = ? WHERE created_at IS NULL",
		"UPDATE plugins SET created_at = ? WHERE created_at IS NULL",
	} {
		_, _ = s.db.ExecContext(ctx, s.prepareQuery(q), backfilledAt)
	}

	// Names saved before they were trimmed on write keep their spaces, and a
	// query by name finds nothing for them. Best-effort and idempotent.
	if n, err := s.trimStoredWorkflowNames(ctx); err != nil {
		slog.Warn("storage: trimming saved workflow names", "error", err, "rewritten", n)
	} else if n > 0 {
		slog.Info("storage: trimmed the spaces around saved workflow names", "rewritten", n)
	}

	// Workflows saved before nodeclean held copies of their connections,
	// passwords included, and credentials typed into steps. Best-effort: a
	// row it cannot clean is still cleaned on every read.
	if n, err := s.CleanStoredWorkflows(ctx); err != nil {
		slog.Warn("storage: cleaning saved workflows", "error", err, "rewritten", n)
	} else if n > 0 {
		slog.Info("storage: removed connection copies, captured samples and typed credentials from saved workflows", "rows", n)
	}

	// 3. Initialize indexes and other tables
	indexQueries := []string{
		// Logs
		"CREATE INDEX IF NOT EXISTS idx_logs_workflow_id ON logs(workflow_id)",
		"CREATE INDEX IF NOT EXISTS idx_logs_source_id ON logs(source_id)",
		"CREATE INDEX IF NOT EXISTS idx_logs_sink_id ON logs(sink_id)",
		"CREATE INDEX IF NOT EXISTS idx_logs_level ON logs(level)",
		"CREATE INDEX IF NOT EXISTS idx_logs_action ON logs(action)",
		"CREATE INDEX IF NOT EXISTS idx_logs_user_id ON logs(user_id)",
		"CREATE INDEX IF NOT EXISTS idx_logs_username ON logs(username)",
		"CREATE INDEX IF NOT EXISTS idx_logs_timestamp ON logs(timestamp)",
		// Composite indexes to accelerate common filtered sorts by timestamp
		"CREATE INDEX IF NOT EXISTS idx_logs_workflow_id_ts ON logs(workflow_id, timestamp DESC)",
		"CREATE INDEX IF NOT EXISTS idx_logs_source_id_ts ON logs(source_id, timestamp DESC)",
		"CREATE INDEX IF NOT EXISTS idx_logs_sink_id_ts ON logs(sink_id, timestamp DESC)",
		"CREATE INDEX IF NOT EXISTS idx_logs_level_ts ON logs(level, timestamp DESC)",
		"CREATE INDEX IF NOT EXISTS idx_logs_action_ts ON logs(action, timestamp DESC)",
		// Workflows
		"CREATE INDEX IF NOT EXISTS idx_workflows_owner ON workflows(owner_id)",
		"CREATE INDEX IF NOT EXISTS idx_workflows_lease_until ON workflows(lease_until)",
		"CREATE INDEX IF NOT EXISTS idx_workflows_vhost ON workflows(vhost)",
		"CREATE INDEX IF NOT EXISTS idx_workflows_worker_active ON workflows(worker_id, active)",
		"CREATE INDEX IF NOT EXISTS idx_workflows_workspace ON workflows(workspace_id)",
		// The order every page of the workflow list is sorted by.
		"CREATE INDEX IF NOT EXISTS idx_workflows_created_at ON workflows(created_at DESC, id DESC)",
		// Sources
		"CREATE INDEX IF NOT EXISTS idx_sources_vhost ON sources(vhost)",
		"CREATE INDEX IF NOT EXISTS idx_sources_worker_active ON sources(worker_id, active)",
		"CREATE INDEX IF NOT EXISTS idx_sources_workspace ON sources(workspace_id)",
		// The order every page of the source list is sorted by.
		"CREATE INDEX IF NOT EXISTS idx_sources_created_at ON sources(created_at DESC, id DESC)",
		"CREATE INDEX IF NOT EXISTS idx_sources_name ON sources(name)",
		// Sinks
		"CREATE INDEX IF NOT EXISTS idx_sinks_vhost ON sinks(vhost)",
		"CREATE INDEX IF NOT EXISTS idx_sinks_worker_active ON sinks(worker_id, active)",
		"CREATE INDEX IF NOT EXISTS idx_sinks_workspace ON sinks(workspace_id)",
		// The order every page of the sink list is sorted by.
		"CREATE INDEX IF NOT EXISTS idx_sinks_created_at ON sinks(created_at DESC, id DESC)",
		// The order every page of the admin lists is sorted by.
		"CREATE INDEX IF NOT EXISTS idx_users_created_at ON users(created_at DESC, id DESC)",
		"CREATE INDEX IF NOT EXISTS idx_vhosts_created_at ON vhosts(created_at DESC, id DESC)",
		"CREATE INDEX IF NOT EXISTS idx_workers_created_at ON workers(created_at DESC, id DESC)",
		"CREATE INDEX IF NOT EXISTS idx_plugins_created_at ON plugins(created_at DESC, id DESC)",
		"CREATE INDEX IF NOT EXISTS idx_sinks_name ON sinks(name)",
		// Workers
		"CREATE INDEX IF NOT EXISTS idx_workers_last_seen ON workers(last_seen)",
		// The built-in ML engine reads its blobs by vhost and key prefix.
		"CREATE INDEX IF NOT EXISTS idx_ml_blobs_key ON ml_blobs(vhost, blob_key, chunk)",
		// Dashboard history. Every read is "this vhost, newer than X, newest
		// first", so the composite covers the filter and the sort together and
		// the purge sweep can range-scan the same index.
		"CREATE INDEX IF NOT EXISTS idx_dashboard_history_vhost_ts ON dashboard_history(vhost, timestamp DESC)",
		// The trace list is "this workflow, newest first, first N": the
		// composite covers the filter and the sort, so the page is an index
		// scan whose cost is the page size rather than the table size.
		"CREATE INDEX IF NOT EXISTS idx_message_traces_wf_started ON message_traces(workflow_id, started_at DESC)",
		// A model's prediction log is read newest first and purged by age,
		// always within one model of one vhost.
		"CREATE INDEX IF NOT EXISTS idx_ml_prediction_logs_model_ts ON ml_prediction_logs(vhost, model, timestamp DESC)",
		// A model's feedback is counted by outcome since a day, always within
		// one model of one vhost.
		"CREATE INDEX IF NOT EXISTS idx_ml_feedback_model_ts ON ml_feedback(vhost, model, created_at)",
		// A vhost's jobs are listed newest first. Runners look for queued
		// jobs and expired claims by status, oldest first, and for callbacks
		// that are due; the purge removes jobs by age.
		"CREATE INDEX IF NOT EXISTS idx_ml_jobs_vhost_created ON ml_jobs(vhost, created_at DESC)",
		"CREATE INDEX IF NOT EXISTS idx_ml_jobs_status_created ON ml_jobs(status, created_at)",
		"CREATE INDEX IF NOT EXISTS idx_ml_jobs_callback ON ml_jobs(callback_status, callback_next_at)",
		"CREATE INDEX IF NOT EXISTS idx_ml_jobs_expires ON ml_jobs(expires_at)",
		"CREATE INDEX IF NOT EXISTS idx_ml_job_results_expires ON ml_job_results(expires_at)",
		// The dead letter page lists a vhost's dead letters newest first, and
		// one workflow's; the purge removes them by age.
		"CREATE INDEX IF NOT EXISTS idx_dead_letters_vhost_failed ON dead_letters(vhost, failed_at DESC)",
		"CREATE INDEX IF NOT EXISTS idx_dead_letters_wf_failed ON dead_letters(workflow_id, failed_at DESC)",
		"CREATE INDEX IF NOT EXISTS idx_dead_letters_failed ON dead_letters(failed_at)",
		// Retention deletes completed form submissions oldest first, in
		// batches; without this every batch is a scan of a table whose rows
		// carry uploaded files.
		"CREATE INDEX IF NOT EXISTS idx_form_submissions_status_ts ON form_submissions(status, timestamp)",
		// Activity › Errors lists a vhost's problems, latest failure first;
		// the purge removes them by age.
		"CREATE INDEX IF NOT EXISTS idx_workflow_errors_vhost_last ON workflow_errors(vhost, last_failed_at DESC)",
		"CREATE INDEX IF NOT EXISTS idx_workflow_errors_last ON workflow_errors(last_failed_at)",
		// Every park looks for the waiting row of its record in its workflow.
		// MySQL refuses an unprefixed TEXT column in an index, and errors here
		// are ignored, so there it falls back to idx_dead_letters_wf_failed.
		"CREATE INDEX IF NOT EXISTS idx_dead_letters_group ON dead_letters(workflow_id, record_key, status)",
		// The reconciliation loop asks every five seconds, on every worker,
		// for the suspended messages that are due. Without this each tick was
		// a full scan of every parked message in the deployment, payload
		// BLOBs included, however many of them were due.
		"CREATE INDEX IF NOT EXISTS idx_suspended_messages_resume_at ON suspended_messages(resume_at)",
	}

	for _, q := range indexQueries {
		// Ignore errors as the index might already exist
		_, _ = s.db.ExecContext(ctx, s.prepareQuery(q))
	}

	_, _ = s.db.ExecContext(ctx, s.prepareQuery("CREATE INDEX IF NOT EXISTS idx_audit_ts ON audit_logs(timestamp DESC)"))
	_, _ = s.db.ExecContext(ctx, s.prepareQuery("CREATE INDEX IF NOT EXISTS idx_audit_user ON audit_logs(user_id)"))
	_, _ = s.db.ExecContext(ctx, s.prepareQuery("CREATE INDEX IF NOT EXISTS idx_audit_entity ON audit_logs(entity_type, entity_id)"))
	_, _ = s.db.ExecContext(ctx, s.prepareQuery("CREATE INDEX IF NOT EXISTS idx_trace_msg ON message_trace_steps(workflow_id, message_id)"))
	// The retention sweep filters on timestamp alone, and idx_trace_msg does not
	// cover it. Without this the hourly purge sequentially scans what is usually
	// the largest table Hermod owns — it stores before_data and after_data, the
	// whole payload twice per node per message. audit_logs has idx_audit_ts for
	// the same reason.
	// The sweep filters (workflow_id, timestamp) now that a window only ever
	// decides its own workflow's traces, so that is what it gets. The old
	// idx_trace_ts(timestamp) matched the unscoped delete that replaced, and
	// is dropped rather than left to be maintained on every insert for a query
	// nothing issues any more.
	_, _ = s.db.ExecContext(ctx, s.prepareQuery("CREATE INDEX IF NOT EXISTS idx_trace_wf_ts ON message_trace_steps(workflow_id, timestamp)"))
	_, _ = s.db.ExecContext(ctx, s.prepareQuery("DROP INDEX IF EXISTS idx_trace_ts"))
	_, _ = s.db.ExecContext(ctx, s.prepareQuery("CREATE INDEX IF NOT EXISTS idx_workflow_versions_id ON workflow_versions(workflow_id, version)"))
	_, _ = s.db.ExecContext(ctx, s.prepareQuery("CREATE INDEX IF NOT EXISTS idx_outbox_status ON outbox(status, created_at)"))

	s.seedPlugins(ctx)

	return nil
}

func (s *sqlStorage) seedPlugins(ctx context.Context) {
	plugins, _ := s.ListPlugins(ctx)
	if len(plugins) > 0 {
		return
	}

	initialPlugins := []storage.Plugin{
		{
			ID:          "openai-pii-filter",
			Name:        "OpenAI PII Filter",
			Description: "Anonymize sensitive data using OpenAI's GPT-4 before it leaves your infrastructure.",
			Author:      "Hermod Core",
			Stars:       128,
			Category:    "Security",
			Certified:   true,
			Type:        "Transformer",
			WasmURL:     "https://github.com/user/hermod-plugins/raw/main/openai-pii-filter.wasm",
		},
		{
			ID:          "slack-connector",
			Name:        "Slack Connector",
			Description: "Send alerts and notifications to Slack channels with advanced formatting.",
			Author:      "Hermod Core",
			Stars:       89,
			Category:    "Connectors",
			Certified:   true,
			Type:        "Connector",
		},
		{
			ID:          "xml-to-json",
			Name:        "XML to JSON",
			Description: "High-performance WASM-based transformer to convert legacy XML payloads to JSON.",
			Author:      "Community",
			Stars:       45,
			Category:    "Transformation",
			Certified:   false,
			Type:        "WASM",
			WasmURL:     "https://github.com/user/hermod-plugins/raw/main/xml-to-json.wasm",
		},
	}

	// The catalogue list sorts on created_at, so the seeds need one too.
	seededAt := time.Now()
	for _, p := range initialPlugins {
		_ = s.execWithRetry(ctx, func() error {
			_, e := s.exec(ctx, s.queries.get(QueryCreatePlugin),
				p.ID, p.Name, p.Description, p.Author, p.Stars, p.Category, p.Certified, p.Type, p.WasmURL, p.Installed, p.InstalledAt, seededAt)
			return e
		})
	}
}

// autoMigrate automatically adds missing columns to tables based on the CREATE TABLE definitions in commonQueries.
// This ensures that existing databases are kept in sync with the current schema without manual migration steps
// for every new field.
// autoMigrate brings the live schema up to what the code expects by adding any
// missing columns, and reports every addition it could not make.
//
// It used to return nothing, and swallowed each failure that was not "column
// already exists" — the line that would have logged it was commented out. A
// column that could not be added therefore left the database missing it while
// Init reported success, and the failure resurfaced later as a query error
// against a column that was never created, with nothing linking the two.
//
// Adding a NOT NULL column without a default to a table that already has rows
// is rejected by SQLite and PostgreSQL alike, and is an ordinary thing for a
// schema change to want. Every deployment upgrade runs this code.
//
// Failures are collected rather than returned at the first one, so an operator
// fixing a broken upgrade gets the whole list instead of one item per restart.
func (s *sqlStorage) autoMigrate(ctx context.Context) error {
	var failures []string

	for _, query := range commonQueries {
		table, body, ok := parseCreateTable(query)
		if !ok {
			continue
		}
		for _, colLine := range splitColumnDefs(body) {
			colName, colType, ok := parseColumnDef(colLine)
			if !ok {
				continue
			}
			if err := s.addColumn(ctx, table, colName, s.alterableType(colType)); err != nil {
				failures = append(failures,
					fmt.Sprintf("%s.%s (%s): %v", table, colName, strings.TrimSpace(colType), err))
			}
		}
	}

	if len(failures) > 0 {
		return fmt.Errorf("the database schema is missing %d column(s) this version needs, "+
			"and they could not be added: %s", len(failures), strings.Join(failures, "; "))
	}
	return nil
}

// parseCreateTable pulls the table name and the column body out of a
// "CREATE TABLE [IF NOT EXISTS] name (...)" statement.
func parseCreateTable(query string) (table, body string, ok bool) {
	q := strings.TrimSpace(query)
	if !strings.HasPrefix(strings.ToUpper(q), "CREATE TABLE") {
		return "", "", false
	}
	q = strings.ReplaceAll(q, "\n", " ")
	q = strings.ReplaceAll(q, "\t", " ")

	before, after, ok := strings.Cut(q, "(")
	if !ok {
		return "", "", false
	}
	headerParts := strings.Fields(strings.TrimSpace(before))
	if len(headerParts) == 0 {
		return "", "", false
	}

	body = after
	if last := strings.LastIndex(body, ")"); last != -1 {
		body = body[:last]
	}
	return headerParts[len(headerParts)-1], body, true
}

// splitColumnDefs splits a CREATE TABLE body on commas, ignoring the ones
// inside parentheses so DECIMAL(10,2) survives intact.
func splitColumnDefs(body string) []string {
	var (
		defs    []string
		current strings.Builder
		depth   int
	)
	for _, r := range body {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
		}
		if r == ',' && depth == 0 {
			defs = append(defs, current.String())
			current.Reset()
			continue
		}
		current.WriteRune(r)
	}
	if current.Len() > 0 {
		defs = append(defs, current.String())
	}
	return defs
}

// parseColumnDef returns the name and type of a column definition, rejecting
// table-level constraints and the primary key, which cannot be added later.
func parseColumnDef(colLine string) (name, colType string, ok bool) {
	colLine = strings.TrimSpace(colLine)
	if colLine == "" {
		return "", "", false
	}

	upper := strings.ToUpper(colLine)
	for _, prefix := range []string{"PRIMARY KEY", "UNIQUE", "CONSTRAINT", "FOREIGN KEY", "CHECK"} {
		if strings.HasPrefix(upper, prefix) {
			return "", "", false
		}
	}

	parts := strings.Fields(colLine)
	if len(parts) < 2 || strings.EqualFold(parts[0], "id") {
		return "", "", false
	}
	return parts[0], strings.Join(parts[1:], " "), true
}

// alterableType strips the parts of a column type that a driver will not accept
// in ADD COLUMN.
func (s *sqlStorage) alterableType(colType string) string {
	if s.driver != "sqlite" {
		return colType
	}
	colType = strings.ReplaceAll(colType, "UNIQUE", "")
	colType = strings.ReplaceAll(colType, "PRIMARY KEY", "")
	if idx := strings.Index(strings.ToUpper(colType), "REFERENCES"); idx != -1 {
		colType = colType[:idx]
	}
	return colType
}

// narrowTraceSteps drops the two columns message_trace_steps no longer writes.
//
// autoMigrate only ever adds columns, which is the right default — but these
// two are the difference between 262 MB and 123 MB per 250k rows, and leaving
// them costs that forever on the largest table Hermod owns. The id is also
// NOT NULL, so the narrowed insert cannot run while it survives.
//
// Every step is best-effort. SQLite cannot drop a primary key at all, and a
// database that refuses either drop is not broken — it just keeps paying for
// the columns, and keeps working, which is the only acceptable outcome for a
// migration that runs unattended at start-up against a table that may be
// enormous. What must not happen is a start-up that fails, or an insert that
// does.
func (s *sqlStorage) narrowTraceSteps(ctx context.Context) {
	// Fixed statements rather than a column name interpolated into DDL. There
	// are exactly two, they are never caller-supplied, and spelling them out
	// keeps that obvious to a reader and to the analyser.
	for _, q := range []string{
		"ALTER TABLE message_trace_steps DROP COLUMN before_data",
		"ALTER TABLE message_trace_steps DROP COLUMN id",
	} {
		_, _ = s.db.ExecContext(ctx, s.prepareQuery(q))
	}
	s.traceStepsKeepsLegacyID = s.traceStepsHasLegacyID(ctx)
}

// traceStepsHasLegacyID and traceStepsHasBeforeData ask the database rather
// than assuming the drops above worked, because each engine refuses for its own
// reasons — SQLite cannot drop a primary key at all.
//
// A zero-row projection is the one probe every dialect answers the same way: it
// parses, so the column resolves, and it reads nothing, so it costs nothing on
// a table with millions of rows. Each spells its query out in full rather than
// taking a column name, so no identifier is ever interpolated into SQL.
func (s *sqlStorage) traceStepsHasLegacyID(ctx context.Context) bool {
	return probeSucceeded(s.db.QueryContext(ctx,
		"SELECT id FROM message_trace_steps WHERE 1 = 0"))
}

func (s *sqlStorage) traceStepsHasBeforeData(ctx context.Context) bool {
	return probeSucceeded(s.db.QueryContext(ctx,
		"SELECT before_data FROM message_trace_steps WHERE 1 = 0"))
}

// probeSucceeded takes the two results of a Query directly so the call above
// reads as one expression.
func probeSucceeded(rows *sql.Rows, err error) bool {
	if err != nil {
		return false
	}
	defer func() { _ = rows.Close() }()
	return rows.Err() == nil
}

// addColumn adds one column, treating "it is already there" as success. That is
// the normal case on every restart after the first.
func (s *sqlStorage) addColumn(ctx context.Context, table, name, colType string) error {
	query := s.prepareQuery(fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", table, name, colType))
	if _, err := s.db.ExecContext(ctx, query); err != nil {
		// SQLSTATE 42701 in Postgres, errno 1060 in MySQL.
		errStr := strings.ToLower(err.Error())
		for _, benign := range []string{"already exists", "duplicate", "42701", "1060"} {
			if strings.Contains(errStr, benign) {
				return nil
			}
		}
		return err
	}
	return nil
}

func (s *sqlStorage) ListSources(ctx context.Context, filter storage.CommonFilter) ([]storage.Source, int, error) {
	baseQuery := s.queries.get(QueryListSources)
	countQuery := s.queries.get(QueryCountSources)
	var args []any
	var where []string

	if filter.Search != "" {
		clause, searchArgs := caseInsensitiveSearch(filter.Search, storage.ConnectorSearchFields...)
		where = append(where, clause)
		args = append(args, searchArgs...)
	}

	if filter.VHost != "" && filter.VHost != "all" {
		where = append(where, "vhost = ?")
		args = append(args, filter.VHost)
	}

	if filter.WorkspaceID != "" {
		where = append(where, "workspace_id = ?")
		args = append(args, filter.WorkspaceID)
	}
	// Un-assignment is written as '', but rows predating the column are NULL.
	if filter.WithoutWorkspace {
		where = append(where, "(workspace_id IS NULL OR workspace_id = '')")
	}

	if filter.WorkerID != "" {
		where = append(where, "worker_id = ?")
		args = append(args, filter.WorkerID)
	}

	if filter.Active != nil {
		where = append(where, "active = ?")
		args = append(args, *filter.Active)
	}

	if len(where) > 0 {
		baseQuery += " WHERE " + strings.Join(where, " AND ")
		countQuery += " WHERE " + strings.Join(where, " AND ")
	}

	var total int
	if err := s.queryRow(ctx, countQuery, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	// Newest first, and id to break ties, because LIMIT/OFFSET below slices
	// whatever order this produces. See ListWorkflows.
	baseQuery += " ORDER BY created_at DESC, id DESC"

	if filter.Limit > 0 {
		baseQuery += " LIMIT ?"
		args = append(args, filter.Limit)
		if filter.Page > 0 {
			baseQuery += " OFFSET ?"
			args = append(args, (filter.Page-1)*filter.Limit)
		}
	}

	rows, err := s.query(ctx, baseQuery, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	sources := []storage.Source{}
	for rows.Next() {
		var src storage.Source
		var status, workerID, workspaceID, configStr, sample, stateStr sql.NullString
		// NULL for any row written before the column existed and not yet
		// reached by the Init backfill.
		var createdAt sql.NullTime
		if err := rows.Scan(&src.ID, &src.Name, &src.Type, &src.VHost, &src.Active, &status, &workerID, &workspaceID, &configStr, &sample, &stateStr, &createdAt); err != nil {
			return nil, 0, err
		}
		if status.Valid {
			src.Status = status.String
		}
		if workerID.Valid {
			src.WorkerID = workerID.String
		}
		if workspaceID.Valid {
			src.WorkspaceID = workspaceID.String
		}
		if createdAt.Valid {
			src.CreatedAt = createdAt.Time
		}
		if sample.Valid {
			src.Sample = sample.String
		}
		if stateStr.Valid {
			if err := json.Unmarshal([]byte(stateStr.String), &src.State); err != nil {
				return nil, 0, err
			}
		}
		if configStr.Valid {
			if err := json.Unmarshal([]byte(configStr.String), &src.Config); err != nil {
				return nil, 0, err
			}
			src.Config = configsecrets.Decrypt(src.Config)
		}
		sources = append(sources, src)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return sources, total, nil
}

func (s *sqlStorage) CreateSource(ctx context.Context, src storage.Source) error {
	configBytes, err := json.Marshal(configsecrets.Encrypt(src.Config))
	if err != nil {
		return err
	}
	stateBytes, _ := json.Marshal(src.State)
	// The list sorts on this, so every row needs one; a caller that supplies one
	// — a backup being restored — keeps it. See CreateWorkflow.
	if src.CreatedAt.IsZero() {
		src.CreatedAt = time.Now()
	}
	exec := func() error {
		_, e := s.exec(ctx, s.queries.get(QueryCreateSource),
			src.ID, src.Name, src.Type, src.VHost, src.Active, src.Status, src.WorkerID, src.WorkspaceID, string(configBytes), src.Sample, string(stateBytes), src.CreatedAt)
		return e
	}
	return s.execWithRetry(ctx, exec)
}

func (s *sqlStorage) UpdateSource(ctx context.Context, src storage.Source) error {
	configBytes, err := json.Marshal(configsecrets.Encrypt(src.Config))
	if err != nil {
		return err
	}
	stateBytes, _ := json.Marshal(src.State)
	exec := func() error {
		_, e := s.exec(ctx, s.queries.get(QueryUpdateSource),
			src.Name, src.Type, src.VHost, src.Active, src.Status, src.WorkerID, src.WorkspaceID, string(configBytes), src.Sample, string(stateBytes), src.ID)
		return e
	}
	return s.execWithRetry(ctx, exec)
}

func (s *sqlStorage) UpdateSourceStatus(ctx context.Context, id string, status string) error {
	exec := func() error {
		_, e := s.exec(ctx, s.queries.get(QueryUpdateSourceStatus), status, id)
		return e
	}
	return s.execWithRetry(ctx, exec)
}

func (s *sqlStorage) UpdateSourceState(ctx context.Context, id string, state map[string]string) error {
	stateBytes, err := json.Marshal(state)
	if err != nil {
		return err
	}
	exec := func() error {
		_, e := s.exec(ctx, s.queries.get(QueryUpdateSourceState), string(stateBytes), id)
		return e
	}
	return s.execWithRetry(ctx, exec)
}

// UpdateSourceSample writes the preview payload and nothing else. The editor
// captures a sample as a side effect of opening a node, and routing that through
// UpdateSource meant the browser's cached copy of every other column was written
// back with it -- reverting a config edit made since that copy was fetched.
func (s *sqlStorage) UpdateSourceSample(ctx context.Context, id string, sample string) error {
	exec := func() error {
		_, e := s.exec(ctx, s.queries.get(QueryUpdateSourceSample), sample, id)
		return e
	}
	return s.execWithRetry(ctx, exec)
}

func (s *sqlStorage) DeleteSource(ctx context.Context, id string) error {
	exec := func() error {
		_, e := s.exec(ctx, s.queries.get(QueryDeleteSource), id)
		return e
	}
	return s.execWithRetry(ctx, exec)
}

func (s *sqlStorage) GetSource(ctx context.Context, id string) (storage.Source, error) {
	var src storage.Source
	var status, workerID, workspaceID, configStr, sample, stateStr sql.NullString
	// NULL for any row written before the column existed and not yet
	// reached by the Init backfill.
	var createdAt sql.NullTime
	err := s.queryRow(ctx, s.queries.get(QueryGetSource), id).
		Scan(&src.ID, &src.Name, &src.Type, &src.VHost, &src.Active, &status, &workerID, &workspaceID, &configStr, &sample, &stateStr, &createdAt)
	if err == sql.ErrNoRows {
		return storage.Source{}, storage.ErrNotFound
	}
	if err != nil {
		return storage.Source{}, err
	}
	if status.Valid {
		src.Status = status.String
	}
	if workerID.Valid {
		src.WorkerID = workerID.String
	}
	if workspaceID.Valid {
		src.WorkspaceID = workspaceID.String
	}
	if createdAt.Valid {
		src.CreatedAt = createdAt.Time
	}
	if sample.Valid {
		src.Sample = sample.String
	}
	if stateStr.Valid {
		if err := json.Unmarshal([]byte(stateStr.String), &src.State); err != nil {
			return storage.Source{}, err
		}
	}
	if configStr.Valid {
		if err := json.Unmarshal([]byte(configStr.String), &src.Config); err != nil {
			return storage.Source{}, err
		}
		src.Config = configsecrets.Decrypt(src.Config)
	}
	return src, nil
}

func (s *sqlStorage) ListSinks(ctx context.Context, filter storage.CommonFilter) ([]storage.Sink, int, error) {
	baseQuery := s.queries.get(QueryListSinks)
	countQuery := s.queries.get(QueryCountSinks)
	var args []any
	var where []string

	if filter.Search != "" {
		clause, searchArgs := caseInsensitiveSearch(filter.Search, storage.ConnectorSearchFields...)
		where = append(where, clause)
		args = append(args, searchArgs...)
	}

	if filter.VHost != "" && filter.VHost != "all" {
		where = append(where, "vhost = ?")
		args = append(args, filter.VHost)
	}

	if filter.WorkspaceID != "" {
		where = append(where, "workspace_id = ?")
		args = append(args, filter.WorkspaceID)
	}
	// Un-assignment is written as '', but rows predating the column are NULL.
	if filter.WithoutWorkspace {
		where = append(where, "(workspace_id IS NULL OR workspace_id = '')")
	}

	if filter.WorkerID != "" {
		where = append(where, "worker_id = ?")
		args = append(args, filter.WorkerID)
	}

	if filter.Active != nil {
		where = append(where, "active = ?")
		args = append(args, *filter.Active)
	}

	if len(where) > 0 {
		baseQuery += " WHERE " + strings.Join(where, " AND ")
		countQuery += " WHERE " + strings.Join(where, " AND ")
	}

	var total int
	if err := s.queryRow(ctx, countQuery, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	// Newest first, and id to break ties, because LIMIT/OFFSET below slices
	// whatever order this produces. See ListWorkflows.
	baseQuery += " ORDER BY created_at DESC, id DESC"

	if filter.Limit > 0 {
		baseQuery += " LIMIT ?"
		args = append(args, filter.Limit)
		if filter.Page > 0 {
			baseQuery += " OFFSET ?"
			args = append(args, (filter.Page-1)*filter.Limit)
		}
	}

	rows, err := s.query(ctx, baseQuery, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	sinks := []storage.Sink{}
	for rows.Next() {
		var snk storage.Sink
		var status, workerID, workspaceID, configStr sql.NullString
		// NULL for any row written before the column existed and not yet
		// reached by the Init backfill.
		var createdAt sql.NullTime
		if err := rows.Scan(&snk.ID, &snk.Name, &snk.Type, &snk.VHost, &snk.Active, &status, &workerID, &workspaceID, &configStr, &createdAt); err != nil {
			return nil, 0, err
		}
		if status.Valid {
			snk.Status = status.String
		}
		if workerID.Valid {
			snk.WorkerID = workerID.String
		}
		if workspaceID.Valid {
			snk.WorkspaceID = workspaceID.String
		}
		if createdAt.Valid {
			snk.CreatedAt = createdAt.Time
		}
		if configStr.Valid {
			if err := json.Unmarshal([]byte(configStr.String), &snk.Config); err != nil {
				return nil, 0, err
			}
			snk.Config = configsecrets.Decrypt(snk.Config)
		}
		sinks = append(sinks, snk)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return sinks, total, nil
}

func (s *sqlStorage) CreateSink(ctx context.Context, snk storage.Sink) error {
	configBytes, err := json.Marshal(configsecrets.Encrypt(snk.Config))
	if err != nil {
		return err
	}
	// The list sorts on this, so every row needs one; a caller that supplies one
	// — a backup being restored — keeps it. See CreateWorkflow.
	if snk.CreatedAt.IsZero() {
		snk.CreatedAt = time.Now()
	}
	exec := func() error {
		_, e := s.exec(ctx, s.queries.get(QueryCreateSink),
			snk.ID, snk.Name, snk.Type, snk.VHost, snk.Active, snk.Status, snk.WorkerID, snk.WorkspaceID, string(configBytes), snk.CreatedAt)
		return e
	}
	return s.execWithRetry(ctx, exec)
}

func (s *sqlStorage) UpdateSink(ctx context.Context, snk storage.Sink) error {
	configBytes, err := json.Marshal(configsecrets.Encrypt(snk.Config))
	if err != nil {
		return err
	}
	exec := func() error {
		_, e := s.exec(ctx, s.queries.get(QueryUpdateSink),
			snk.Name, snk.Type, snk.VHost, snk.Active, snk.Status, snk.WorkerID, snk.WorkspaceID, string(configBytes), snk.ID)
		return e
	}
	return s.execWithRetry(ctx, exec)
}

func (s *sqlStorage) UpdateSinkStatus(ctx context.Context, id string, status string) error {
	exec := func() error {
		_, e := s.exec(ctx, s.queries.get(QueryUpdateSinkStatus), status, id)
		return e
	}
	return s.execWithRetry(ctx, exec)
}

func (s *sqlStorage) DeleteSink(ctx context.Context, id string) error {
	exec := func() error {
		_, e := s.exec(ctx, s.queries.get(QueryDeleteSink), id)
		return e
	}
	return s.execWithRetry(ctx, exec)
}

func (s *sqlStorage) GetSink(ctx context.Context, id string) (storage.Sink, error) {
	var snk storage.Sink
	var status, workerID, workspaceID, configStr sql.NullString
	// NULL for any row written before the column existed and not yet
	// reached by the Init backfill.
	var createdAt sql.NullTime
	err := s.queryRow(ctx, s.queries.get(QueryGetSink), id).
		Scan(&snk.ID, &snk.Name, &snk.Type, &snk.VHost, &snk.Active, &status, &workerID, &workspaceID, &configStr, &createdAt)
	if err == sql.ErrNoRows {
		return storage.Sink{}, storage.ErrNotFound
	}
	if err != nil {
		return storage.Sink{}, err
	}
	if status.Valid {
		snk.Status = status.String
	}
	if workerID.Valid {
		snk.WorkerID = workerID.String
	}
	if workspaceID.Valid {
		snk.WorkspaceID = workspaceID.String
	}
	if createdAt.Valid {
		snk.CreatedAt = createdAt.Time
	}
	if configStr.Valid {
		if err := json.Unmarshal([]byte(configStr.String), &snk.Config); err != nil {
			return storage.Sink{}, err
		}
		snk.Config = configsecrets.Decrypt(snk.Config)
	}
	return snk, nil
}

// isSQLiteBusyError returns true if the error appears to be a SQLite busy/locked condition.
func isSQLiteBusyError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	// modernc.org/sqlite typically formats as: "database is locked (5) (SQLITE_BUSY)"
	// We also check for generic "database is locked" and SQLITE_BUSY presence.
	return strings.Contains(msg, "database is locked") || strings.Contains(msg, "sqlite_busy")
}

// execWithRetry executes the provided function, retrying on SQLITE_BUSY with exponential backoff.
// Respects context cancellation/deadlines.
func (s *sqlStorage) execWithRetry(ctx context.Context, fn func() error) error {
	// Fast path
	if err := fn(); err != nil {
		if !isSQLiteBusyError(err) {
			return err
		}
		// Retry on busy below
		backoff := 50 * time.Millisecond
		// total ~ 50ms + 100 + 200 + 400 + 800 + 1600 ~= 3.2s
		const maxAttempts = 6
		var lastErr error
		for i := 1; i < maxAttempts; i++ {
			// Wait respecting context
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(backoff):
			}
			if e := fn(); e == nil {
				return nil
			} else {
				lastErr = e
				if !isSQLiteBusyError(e) {
					return e
				}
			}
			// Exponential backoff with cap
			if backoff < 2*time.Second {
				backoff *= 2
				if backoff > 2*time.Second {
					backoff = 2 * time.Second
				}
			}
		}
		return lastErr
	}
	return nil
}

func (s *sqlStorage) ListUsers(ctx context.Context, filter storage.CommonFilter) ([]storage.User, int, error) {
	baseQuery := s.queries.get(QueryListUsers)
	countQuery := s.queries.get(QueryCountUsers)
	var args []any
	var where []string

	if filter.Search != "" {
		clause, searchArgs := caseInsensitiveSearch(filter.Search, storage.UserSearchFields...)
		where = append(where, clause)
		args = append(args, searchArgs...)
	}

	if len(where) > 0 {
		baseQuery += " WHERE " + strings.Join(where, " AND ")
		countQuery += " WHERE " + strings.Join(where, " AND ")
	}

	var total int
	if err := s.queryRow(ctx, countQuery, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	// Newest first, and id to break ties, because LIMIT/OFFSET below slices
	// whatever order this produces. See ListWorkflows.
	baseQuery += " ORDER BY created_at DESC, id DESC"

	if filter.Limit > 0 {
		baseQuery += " LIMIT ?"
		args = append(args, filter.Limit)
		if filter.Page > 0 {
			baseQuery += " OFFSET ?"
			args = append(args, (filter.Page-1)*filter.Limit)
		}
	}

	rows, err := s.query(ctx, baseQuery, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	users := []storage.User{}
	for rows.Next() {
		var user storage.User
		var vhostsStr, fullName, email sql.NullString
		// NULL for any row written before the column existed and not yet
		// reached by the Init backfill.
		var createdAt sql.NullTime
		if err := rows.Scan(&user.ID, &user.Username, &fullName, &email, &user.Role, &vhostsStr, &user.TwoFactorEnabled, &createdAt); err != nil {
			return nil, 0, err
		}
		user.FullName = fullName.String
		if createdAt.Valid {
			user.CreatedAt = createdAt.Time
		}
		user.Email = email.String
		if vhostsStr.Valid && vhostsStr.String != "" {
			if err := json.Unmarshal([]byte(vhostsStr.String), &user.VHosts); err != nil {
				return nil, 0, err
			}
		}
		users = append(users, user)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return users, total, nil
}

func (s *sqlStorage) CreateUser(ctx context.Context, user storage.User) error {
	vhostsBytes, err := json.Marshal(user.VHosts)
	if err != nil {
		return err
	}
	// The list sorts on this, so every row needs one; a caller that supplies one
	// — a backup being restored — keeps it. See CreateWorkflow.
	if user.CreatedAt.IsZero() {
		user.CreatedAt = time.Now()
	}
	_, err = s.exec(ctx, s.queries.get(QueryCreateUser),
		user.ID, user.Username, user.Password, user.FullName, user.Email, user.Role, string(vhostsBytes), user.TwoFactorEnabled, user.TwoFactorSecret, user.CreatedAt)
	return err
}

func (s *sqlStorage) UpdateUser(ctx context.Context, user storage.User) error {
	vhostsBytes, err := json.Marshal(user.VHosts)
	if err != nil {
		return err
	}
	if user.Password != "" {
		_, err = s.exec(ctx, s.queries.get(QueryUpdateUser),
			user.Username, user.Password, user.FullName, user.Email, user.Role, string(vhostsBytes), user.TwoFactorEnabled, user.TwoFactorSecret, user.ID)
	} else {
		_, err = s.exec(ctx, s.queries.get(QueryUpdateUserNoPassword),
			user.Username, user.FullName, user.Email, user.Role, string(vhostsBytes), user.TwoFactorEnabled, user.TwoFactorSecret, user.ID)
	}
	return err
}

func (s *sqlStorage) DeleteUser(ctx context.Context, id string) error {
	_, err := s.exec(ctx, s.queries.get(QueryDeleteUser), id)
	return err
}

func (s *sqlStorage) GetUser(ctx context.Context, id string) (storage.User, error) {
	var user storage.User
	var vhostsStr, fullName, email, secret sql.NullString
	// NULL for any row written before the column existed and not yet
	// reached by the Init backfill.
	var createdAt sql.NullTime
	err := s.queryRow(ctx, s.queries.get(QueryGetUser), id).
		Scan(&user.ID, &user.Username, &user.Password, &fullName, &email, &user.Role, &vhostsStr, &user.TwoFactorEnabled, &secret, &createdAt)
	if err == sql.ErrNoRows {
		return storage.User{}, storage.ErrNotFound
	}
	if err != nil {
		return storage.User{}, err
	}
	user.FullName = fullName.String
	if createdAt.Valid {
		user.CreatedAt = createdAt.Time
	}
	user.Email = email.String
	user.TwoFactorSecret = secret.String
	if vhostsStr.Valid && vhostsStr.String != "" {
		if err := json.Unmarshal([]byte(vhostsStr.String), &user.VHosts); err != nil {
			return storage.User{}, err
		}
	}
	return user, nil
}

func (s *sqlStorage) GetUserByUsername(ctx context.Context, username string) (storage.User, error) {
	var user storage.User
	var vhostsStr, fullName, email, secret sql.NullString
	// NULL for any row written before the column existed and not yet
	// reached by the Init backfill.
	var createdAt sql.NullTime
	err := s.queryRow(ctx, s.queries.get(QueryGetUserByUsername), username).
		Scan(&user.ID, &user.Username, &user.Password, &fullName, &email, &user.Role, &vhostsStr, &user.TwoFactorEnabled, &secret, &createdAt)
	if err == sql.ErrNoRows {
		return storage.User{}, storage.ErrNotFound
	}
	if err != nil {
		return storage.User{}, err
	}
	user.FullName = fullName.String
	if createdAt.Valid {
		user.CreatedAt = createdAt.Time
	}
	user.Email = email.String
	user.TwoFactorSecret = secret.String
	if vhostsStr.Valid && vhostsStr.String != "" {
		if err := json.Unmarshal([]byte(vhostsStr.String), &user.VHosts); err != nil {
			return storage.User{}, err
		}
	}
	return user, nil
}

func (s *sqlStorage) GetUserByEmail(ctx context.Context, email string) (storage.User, error) {
	var user storage.User
	var vhostsStr, fullName, emailStr, secret sql.NullString
	// NULL for any row written before the column existed and not yet
	// reached by the Init backfill.
	var createdAt sql.NullTime
	err := s.queryRow(ctx, s.queries.get(QueryGetUserByEmail), email).
		Scan(&user.ID, &user.Username, &user.Password, &fullName, &emailStr, &user.Role, &vhostsStr, &user.TwoFactorEnabled, &secret, &createdAt)
	if err == sql.ErrNoRows {
		return storage.User{}, storage.ErrNotFound
	}
	if err != nil {
		return storage.User{}, err
	}
	user.FullName = fullName.String
	if createdAt.Valid {
		user.CreatedAt = createdAt.Time
	}
	user.Email = emailStr.String
	user.TwoFactorSecret = secret.String
	if vhostsStr.Valid && vhostsStr.String != "" {
		if err := json.Unmarshal([]byte(vhostsStr.String), &user.VHosts); err != nil {
			return storage.User{}, err
		}
	}
	return user, nil
}

func (s *sqlStorage) ListWorkspaces(ctx context.Context) ([]storage.Workspace, error) {
	rows, err := s.query(ctx, s.queries.get(QueryListWorkspaces))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	wss := []storage.Workspace{}
	for rows.Next() {
		var ws storage.Workspace
		var desc sql.NullString
		if err := rows.Scan(&ws.ID, &ws.Name, &desc, &ws.MaxWorkflows, &ws.MaxCPU, &ws.MaxMemory, &ws.MaxThroughput, &ws.CreatedAt); err != nil {
			return nil, err
		}
		ws.Description = desc.String
		wss = append(wss, ws)
	}
	return wss, nil
}

func (s *sqlStorage) CreateWorkspace(ctx context.Context, ws storage.Workspace) error {
	if ws.ID == "" {
		ws.ID = uuid.New().String()
	}
	if ws.CreatedAt.IsZero() {
		ws.CreatedAt = time.Now()
	}
	exec := func() error {
		_, e := s.exec(ctx, s.queries.get(QueryCreateWorkspace), ws.ID, ws.Name, ws.Description, ws.MaxWorkflows, ws.MaxCPU, ws.MaxMemory, ws.MaxThroughput, ws.CreatedAt)
		return e
	}
	return s.execWithRetry(ctx, exec)
}

// UpdateWorkspace rewrites the mutable columns. id and created_at are not
// among them: a rename must not orphan the members keyed on the id, and
// created_at is the row's birth, not its last touch.
func (s *sqlStorage) UpdateWorkspace(ctx context.Context, ws storage.Workspace) error {
	// UPDATE ... WHERE id = ? on a missing row is a silent no-op, which would
	// answer 200 for a workspace that does not exist.
	if _, err := s.GetWorkspace(ctx, ws.ID); err != nil {
		return err
	}
	exec := func() error {
		_, e := s.exec(ctx, s.queries.get(QueryUpdateWorkspace),
			ws.Name, ws.Description, ws.MaxWorkflows, ws.MaxCPU, ws.MaxMemory, ws.MaxThroughput, ws.ID)
		return e
	}
	return s.execWithRetry(ctx, exec)
}

func (s *sqlStorage) DeleteWorkspace(ctx context.Context, id string) error {
	exec := func() error {
		_, e := s.exec(ctx, s.queries.get(QueryDeleteWorkspace), id)
		return e
	}
	return s.execWithRetry(ctx, exec)
}

// ClearWorkspaceAssignments un-assigns the workspace's members. It is not run
// inside a transaction on purpose: each statement is idempotent, and a partial
// sweep leaves fewer orphans than not sweeping at all. The count is advisory
// (it feeds the audit log), so a driver that cannot report RowsAffected
// contributes zero rather than failing the delete.
func (s *sqlStorage) ClearWorkspaceAssignments(ctx context.Context, workspaceID string) (int, error) {
	if workspaceID == "" {
		return 0, nil
	}
	total := 0
	for _, q := range []string{
		QueryClearWorkflowWorkspace,
		QueryClearSourceWorkspace,
		QueryClearSinkWorkspace,
	} {
		query := s.queries.get(q)
		// affected is reset per attempt, not accumulated across them: a busy
		// retry re-runs the same statement and would otherwise count twice.
		affected := 0
		exec := func() error {
			affected = 0
			res, e := s.exec(ctx, query, workspaceID)
			if e != nil {
				return e
			}
			if n, e2 := res.RowsAffected(); e2 == nil {
				affected = int(n)
			}
			return nil
		}
		if err := s.execWithRetry(ctx, exec); err != nil {
			return total, err
		}
		total += affected
	}
	return total, nil
}

func (s *sqlStorage) GetWorkspace(ctx context.Context, id string) (storage.Workspace, error) {
	// Through queryRow, not db.QueryRowContext: the query is written with `?`
	// placeholders and only prepareQuery rewrites them to `$1` for pgx. Calling
	// the driver directly made this the one read that always failed on
	// PostgreSQL with "syntax error at end of input", and because every caller
	// treated a GetWorkspace error as "no quota to apply", the workspace quotas
	// silently did not exist on any PostgreSQL deployment.
	row := s.queryRow(ctx, s.queries.get(QueryGetWorkspace), id)
	var ws storage.Workspace
	var desc sql.NullString
	err := row.Scan(&ws.ID, &ws.Name, &desc, &ws.MaxWorkflows, &ws.MaxCPU, &ws.MaxMemory, &ws.MaxThroughput, &ws.CreatedAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return storage.Workspace{}, storage.ErrNotFound
		}
		return storage.Workspace{}, err
	}
	ws.Description = desc.String
	return ws, nil
}

func (s *sqlStorage) ListVHosts(ctx context.Context, filter storage.CommonFilter) ([]storage.VHost, int, error) {
	baseQuery := s.queries.get(QueryListVHosts)
	countQuery := s.queries.get(QueryCountVHosts)
	var args []any
	var where []string

	if filter.Search != "" {
		clause, searchArgs := caseInsensitiveSearch(filter.Search, storage.VHostSearchFields...)
		where = append(where, clause)
		args = append(args, searchArgs...)
	}

	if len(where) > 0 {
		baseQuery += " WHERE " + strings.Join(where, " AND ")
		countQuery += " WHERE " + strings.Join(where, " AND ")
	}

	var total int
	if err := s.queryRow(ctx, countQuery, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	// Newest first, and id to break ties, because LIMIT/OFFSET below slices
	// whatever order this produces. See ListWorkflows.
	baseQuery += " ORDER BY created_at DESC, id DESC"

	if filter.Limit > 0 {
		baseQuery += " LIMIT ?"
		args = append(args, filter.Limit)
		if filter.Page > 0 {
			baseQuery += " OFFSET ?"
			args = append(args, (filter.Page-1)*filter.Limit)
		}
	}

	rows, err := s.query(ctx, baseQuery, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	vhosts := []storage.VHost{}
	for rows.Next() {
		var vhost storage.VHost
		var desc sql.NullString
		// NULL for any row written before the column existed and not yet
		// reached by the Init backfill.
		var createdAt sql.NullTime
		if err := rows.Scan(&vhost.ID, &vhost.Name, &desc, &createdAt); err != nil {
			return nil, 0, err
		}
		vhost.Description = desc.String
		if createdAt.Valid {
			vhost.CreatedAt = createdAt.Time
		}
		vhosts = append(vhosts, vhost)
	}
	return vhosts, total, nil
}

func (s *sqlStorage) CreateVHost(ctx context.Context, vhost storage.VHost) error {
	// Guard against rows with an empty primary key, which cannot be edited or
	// deleted later. The vhost name is UNIQUE and serves as a stable fallback id.
	if vhost.ID == "" {
		vhost.ID = vhost.Name
	}
	// The list sorts on this, so every row needs one; a caller that supplies one
	// — a backup being restored — keeps it. See CreateWorkflow.
	if vhost.CreatedAt.IsZero() {
		vhost.CreatedAt = time.Now()
	}
	_, err := s.exec(ctx, s.queries.get(QueryCreateVHost),
		vhost.ID, vhost.Name, vhost.Description, vhost.CreatedAt)
	return err
}

// DeleteVHost removes the vhost and the secrets, models, prediction logs,
// training scripts, ML jobs, ML quotas and AI budget it holds. All are keyed
// by the vhost's name, so one left behind would be inherited by the next vhost
// created under that name.
func (s *sqlStorage) DeleteVHost(ctx context.Context, id string) error {
	vhost, err := s.GetVHost(ctx, id)
	if err != nil && !errors.Is(err, storage.ErrNotFound) {
		return err
	}
	if err == nil && vhost.Name != "" {
		if err := s.DeleteVHostSecrets(ctx, vhost.Name); err != nil {
			return err
		}
		if err := s.DeleteMLModels(ctx, vhost.Name); err != nil {
			return err
		}
		if err := s.DeleteMLPredictionLogs(ctx, vhost.Name, ""); err != nil {
			return err
		}
		if err := s.DeleteMLScripts(ctx, vhost.Name); err != nil {
			return err
		}
		if _, err := s.DeleteMLBlobs(ctx, vhost.Name, ""); err != nil {
			return err
		}
		if err := s.DeleteMLJobs(ctx, vhost.Name); err != nil {
			return err
		}
		if err := s.DeleteMLQuotas(ctx, vhost.Name); err != nil {
			return err
		}
		if err := s.DeleteMLSchedules(ctx, vhost.Name); err != nil {
			return err
		}
		if err := s.DeleteMLFeedback(ctx, vhost.Name, ""); err != nil {
			return err
		}
		if err := s.DeleteAIBudgets(ctx, vhost.Name); err != nil {
			return err
		}
		if err := s.DeleteAISettings(ctx, vhost.Name); err != nil {
			return err
		}
		if err := s.DeleteAgents(ctx, vhost.Name); err != nil {
			return err
		}
	}
	_, err = s.exec(ctx, s.queries.get(QueryDeleteVHost), id)
	return err
}

func (s *sqlStorage) GetVHost(ctx context.Context, id string) (storage.VHost, error) {
	var vhost storage.VHost
	var desc sql.NullString
	// NULL for any row written before the column existed and not yet
	// reached by the Init backfill.
	var createdAt sql.NullTime
	err := s.queryRow(ctx, s.queries.get(QueryGetVHost), id).
		Scan(&vhost.ID, &vhost.Name, &desc, &createdAt)
	if err == sql.ErrNoRows {
		return storage.VHost{}, storage.ErrNotFound
	}
	if err != nil {
		return storage.VHost{}, err
	}
	vhost.Description = desc.String
	if createdAt.Valid {
		vhost.CreatedAt = createdAt.Time
	}
	return vhost, nil
}

// ListWorkflows returns a page of workflows matching the provided filter along with the total count.
// It supports optional vhost scoping, fuzzy name search, and pagination via Limit/Page fields.
func (s *sqlStorage) ListWorkflows(ctx context.Context, filter storage.CommonFilter) ([]storage.Workflow, int, error) {
	query := s.queries.get(QueryListWorkflows)
	if !strings.Contains(strings.ToUpper(query), "WHERE") {
		query += " WHERE 1=1"
	}
	args := []any{}

	if filter.VHost != "" && filter.VHost != "all" {
		query += " AND vhost = ?"
		args = append(args, filter.VHost)
	}

	if filter.Search != "" {
		clause, searchArgs := caseInsensitiveSearch(filter.Search, storage.WorkflowSearchFields...)
		query += " AND " + clause
		args = append(args, searchArgs...)
	}

	if filter.WorkspaceID != "" {
		query += " AND workspace_id = ?"
		args = append(args, filter.WorkspaceID)
	}
	if filter.WithoutWorkspace {
		query += " AND (workspace_id IS NULL OR workspace_id = '')"
	}
	if filter.WorkerID != "" {
		query += " AND worker_id = ?"
		args = append(args, filter.WorkerID)
	}
	if filter.OwnerID != "" {
		query += " AND owner_id = ?"
		args = append(args, filter.OwnerID)
	}
	if filter.Active != nil {
		query += " AND active = ?"
		args = append(args, *filter.Active)
	}

	var total int
	countQuery := s.queries.get(QueryCountWorkflows)
	if !strings.Contains(strings.ToUpper(countQuery), "WHERE") {
		countQuery += " WHERE 1=1"
	}
	countArgs := []any{}
	if filter.VHost != "" && filter.VHost != "all" {
		countQuery += " AND vhost = ?"
		countArgs = append(countArgs, filter.VHost)
	}
	if filter.WorkspaceID != "" {
		countQuery += " AND workspace_id = ?"
		countArgs = append(countArgs, filter.WorkspaceID)
	}
	if filter.WithoutWorkspace {
		countQuery += " AND (workspace_id IS NULL OR workspace_id = '')"
	}
	if filter.WorkerID != "" {
		countQuery += " AND worker_id = ?"
		countArgs = append(countArgs, filter.WorkerID)
	}
	if filter.OwnerID != "" {
		countQuery += " AND owner_id = ?"
		countArgs = append(countArgs, filter.OwnerID)
	}
	if filter.Active != nil {
		countQuery += " AND active = ?"
		countArgs = append(countArgs, *filter.Active)
	}
	if filter.Search != "" {
		clause, searchArgs := caseInsensitiveSearch(filter.Search, storage.WorkflowSearchFields...)
		countQuery += " AND " + clause
		countArgs = append(countArgs, searchArgs...)
	}

	if err := s.queryRow(ctx, countQuery, countArgs...).Scan(&total); err != nil {
		return nil, 0, err
	}

	// Newest first, and id to break ties, because LIMIT/OFFSET below slices
	// whatever order this produces. Without a total order two workflows created
	// in the same instant can swap places between two queries, which shows up as
	// one of them appearing on both pages and the other on neither.
	query += " ORDER BY created_at DESC, id DESC"

	if filter.Limit > 0 {
		query += " LIMIT ?"
		args = append(args, filter.Limit)
		if filter.Page > 0 {
			query += " OFFSET ?"
			args = append(args, (filter.Page-1)*filter.Limit)
		}
	}

	rows, err := s.query(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	wfs := []storage.Workflow{}
	for rows.Next() {
		var wf storage.Workflow
		var nodesJSON, edgesJSON, tagsJSON sql.NullString
		var leaseUntil sql.NullTime
		var ownerID sql.NullString
		var dlqSinkID, retryInterval, reconnectInterval sql.NullString
		var deadLetters, prioritizeDLQ, dryRun sql.NullBool
		var onFailure, haltJSON sql.NullString
		var keyFieldsJSON sql.NullString
		var maxRetries, retentionDays, dlqThreshold sql.NullInt64
		var schemaType, schema, cron, idleTimeout, tier, workspaceID, traceRetention, auditRetention sql.NullString
		var traceSampleRate sql.NullFloat64
		var cpuReq, memReq sql.NullFloat64
		var throughputReq, totalProcessed, totalErrors, totalLag sql.NullInt64
		// NULL for any workflow written before the column existed and not yet
		// reached by the Init backfill.
		var createdAt sql.NullTime
		if err := rows.Scan(&wf.ID, &wf.Name, &wf.VHost, &wf.Active, &wf.Status, &wf.WorkerID, &ownerID, &leaseUntil, &nodesJSON, &edgesJSON, &dlqSinkID, &deadLetters, &keyFieldsJSON, &prioritizeDLQ, &maxRetries, &retryInterval, &reconnectInterval, &dryRun, &schemaType, &schema, &retentionDays, &cron, &idleTimeout, &tier, &traceSampleRate, &dlqThreshold, &tagsJSON, &workspaceID, &traceRetention, &auditRetention, &cpuReq, &memReq, &throughputReq, &totalProcessed, &totalErrors, &totalLag, &onFailure, &haltJSON, &createdAt); err != nil {
			return nil, 0, err
		}
		if cpuReq.Valid {
			wf.CPURequest = cpuReq.Float64
		}
		if memReq.Valid {
			wf.MemoryRequest = memReq.Float64
		}
		if throughputReq.Valid {
			wf.ThroughputRequest = int(throughputReq.Int64)
		}
		if totalProcessed.Valid {
			wf.TotalProcessed = uint64(totalProcessed.Int64)
		}
		if totalErrors.Valid {
			wf.TotalErrors = uint64(totalErrors.Int64)
		}
		if totalLag.Valid {
			wf.TotalLag = uint64(totalLag.Int64)
		}
		if createdAt.Valid {
			wf.CreatedAt = createdAt.Time
		}
		if traceRetention.Valid {
			wf.TraceRetention = traceRetention.String
		}
		if auditRetention.Valid {
			wf.AuditRetention = auditRetention.String
		}
		if workspaceID.Valid {
			wf.WorkspaceID = workspaceID.String
		}
		if dryRun.Valid {
			wf.DryRun = dryRun.Bool
		}
		if traceSampleRate.Valid {
			wf.TraceSampleRate = traceSampleRate.Float64
		}
		if ownerID.Valid {
			wf.OwnerID = ownerID.String
		}
		if leaseUntil.Valid {
			t := leaseUntil.Time
			wf.LeaseUntil = &t
		}
		// A dead-letter sink named by an earlier release keeps dead letters on.
		wf.DeadLetters = deadLetters.Bool || (dlqSinkID.Valid && dlqSinkID.String != "")
		wf.DeadLetterKeyFields = parseDeadLetterKeyFields(keyFieldsJSON)
		wf.OnFailure, wf.Halt = onFailure.String, decodeWorkflowHalt(haltJSON)
		if prioritizeDLQ.Valid {
			wf.PrioritizeDLQ = prioritizeDLQ.Bool
		}
		if maxRetries.Valid {
			wf.MaxRetries = int(maxRetries.Int64)
		}
		if dlqThreshold.Valid {
			wf.DLQThreshold = int(dlqThreshold.Int64)
		}
		if retryInterval.Valid {
			wf.RetryInterval = retryInterval.String
		}
		if reconnectInterval.Valid {
			wf.ReconnectInterval = reconnectInterval.String
		}
		if schemaType.Valid {
			wf.SchemaType = schemaType.String
		}
		if schema.Valid {
			wf.Schema = schema.String
		}
		if cron.Valid {
			wf.Cron = cron.String
		}
		if idleTimeout.Valid {
			wf.IdleTimeout = idleTimeout.String
		}
		if tier.Valid {
			wf.Tier = storage.WorkflowTier(tier.String)
		}
		if retentionDays.Valid {
			val := int(retentionDays.Int64)
			wf.RetentionDays = &val
		}
		if nodesJSON.Valid && nodesJSON.String != "" {
			json.Unmarshal([]byte(nodesJSON.String), &wf.Nodes)
			wf.Nodes, _ = nodeclean.Nodes(wf.Nodes)
		}
		if edgesJSON.Valid && edgesJSON.String != "" {
			json.Unmarshal([]byte(edgesJSON.String), &wf.Edges)
		}
		if tagsJSON.Valid && tagsJSON.String != "" {
			json.Unmarshal([]byte(tagsJSON.String), &wf.Tags)
		}
		wfs = append(wfs, wf)
	}
	return wfs, total, nil
}

func (s *sqlStorage) CreateWorkflow(ctx context.Context, wf storage.Workflow) error {
	wf.Name = strings.TrimSpace(wf.Name)
	if wf.ID == "" {
		wf.ID = uuid.New().String()
	}
	nodes, err := nodeclean.ForWrite(ctx, s, wf.VHost, wf.ID, wf.Nodes)
	if err != nil {
		return err
	}
	nodesJSON, _ := json.Marshal(nodes)
	edgesJSON, _ := json.Marshal(wf.Edges)
	tagsJSON, _ := json.Marshal(wf.Tags)
	// The list sorts on this, so every row needs one. Stamping it here rather
	// than at the four handlers that create workflows means a fifth cannot
	// forget; a caller that supplies one — a backup being restored — keeps it.
	if wf.CreatedAt.IsZero() {
		wf.CreatedAt = time.Now()
	}
	exec := func() error {
		_, e := s.exec(ctx,
			s.queries.get(QueryCreateWorkflow),
			wf.ID, wf.Name, wf.VHost, wf.Active, wf.Status, wf.WorkerID, string(nodesJSON), string(edgesJSON), "", wf.DeadLetters, deadLetterKeyFieldsJSON(wf.DeadLetterKeyFields), wf.PrioritizeDLQ, wf.MaxRetries, wf.RetryInterval, wf.ReconnectInterval, wf.DryRun, wf.SchemaType, wf.Schema, wf.RetentionDays, wf.Cron, wf.IdleTimeout, string(wf.Tier), wf.TraceSampleRate, wf.DLQThreshold, string(tagsJSON), wf.WorkspaceID, wf.TraceRetention, wf.AuditRetention, wf.CPURequest, wf.MemoryRequest, wf.ThroughputRequest, wf.TotalProcessed, wf.TotalErrors, wf.TotalLag, wf.OnFailure, wf.CreatedAt,
		)
		return e
	}
	return s.execWithRetry(ctx, exec)
}

// UpdateWorkflow updates an existing workflow's metadata and topology (nodes/edges) by ID.
func (s *sqlStorage) UpdateWorkflow(ctx context.Context, wf storage.Workflow) error {
	wf.Name = strings.TrimSpace(wf.Name)
	nodes, err := nodeclean.ForWrite(ctx, s, wf.VHost, wf.ID, wf.Nodes)
	if err != nil {
		return err
	}
	nodesJSON, _ := json.Marshal(nodes)
	edgesJSON, _ := json.Marshal(wf.Edges)
	tagsJSON, _ := json.Marshal(wf.Tags)
	exec := func() error {
		_, e := s.exec(ctx,
			s.queries.get(QueryUpdateWorkflow),
			wf.Name, wf.VHost, wf.Active, wf.Status, wf.WorkerID, string(nodesJSON), string(edgesJSON), "", wf.DeadLetters, deadLetterKeyFieldsJSON(wf.DeadLetterKeyFields), wf.PrioritizeDLQ, wf.MaxRetries, wf.RetryInterval, wf.ReconnectInterval, wf.DryRun, wf.SchemaType, wf.Schema, wf.RetentionDays, wf.Cron, wf.IdleTimeout, string(wf.Tier), wf.TraceSampleRate, wf.DLQThreshold, string(tagsJSON), wf.WorkspaceID, wf.TraceRetention, wf.AuditRetention, wf.CPURequest, wf.MemoryRequest, wf.ThroughputRequest, wf.TotalProcessed, wf.TotalErrors, wf.TotalLag, wf.OnFailure, wf.ID,
		)
		return e
	}
	return s.execWithRetry(ctx, exec)
}

func (s *sqlStorage) UpdateWorkflowStatus(ctx context.Context, id string, status string) error {
	exec := func() error {
		_, e := s.exec(ctx, s.queries.get(QueryUpdateWorkflowStatus), status, id)
		return e
	}
	return s.execWithRetry(ctx, exec)
}

// SetWorkflowHalt records the pause the workflow is in; nil clears it.
func (s *sqlStorage) SetWorkflowHalt(ctx context.Context, id string, h *storage.WorkflowHalt) error {
	var v any
	if h != nil {
		b, err := json.Marshal(h)
		if err != nil {
			return fmt.Errorf("encoding the pause of workflow %s: %w", id, err)
		}
		v = string(b)
	}
	return s.execWithRetry(ctx, func() error {
		_, e := s.exec(ctx, s.queries.get(QuerySetWorkflowHalt), v, id)
		return e
	})
}

// decodeWorkflowHalt reads the halt column. A value that does not parse is
// treated as no pause: it can only come from a hand edit, and a workflow that
// cannot be listed is worse than one whose banner is missing.
func decodeWorkflowHalt(v sql.NullString) *storage.WorkflowHalt {
	if !v.Valid || v.String == "" {
		return nil
	}
	var h storage.WorkflowHalt
	if err := json.Unmarshal([]byte(v.String), &h); err != nil {
		return nil
	}
	return &h
}

func (s *sqlStorage) UpdateWorkflowStats(ctx context.Context, id string, processed, errors, lag uint64) error {
	exec := func() error {
		_, e := s.exec(ctx, s.queries.get(QueryUpdateWorkflowStats), processed, errors, lag, id)
		return e
	}
	return s.execWithRetry(ctx, exec)
}

func (s *sqlStorage) DeleteWorkflow(ctx context.Context, id string) error {
	exec := func() error {
		_, e := s.exec(ctx, s.queries.get(QueryDeleteWorkflow), id)
		return e
	}
	return s.execWithRetry(ctx, exec)
}

func (s *sqlStorage) GetWorkflow(ctx context.Context, id string) (storage.Workflow, error) {
	row := s.queryRow(ctx, s.queries.get(QueryGetWorkflow), id)
	var wf storage.Workflow
	var nodesJSON, edgesJSON, tagsJSON sql.NullString
	var leaseUntil sql.NullTime
	var ownerID sql.NullString
	var dlqSinkID, retryInterval, reconnectInterval sql.NullString
	var deadLetters, prioritizeDLQ, dryRun sql.NullBool
	var onFailure, haltJSON sql.NullString
	var keyFieldsJSON sql.NullString
	var maxRetries, retentionDays, dlqThreshold sql.NullInt64
	var schemaType, schema, cron, idleTimeout, tier, workspaceID, traceRetention, auditRetention sql.NullString
	var traceSampleRate sql.NullFloat64
	var cpuReq, memReq sql.NullFloat64
	var throughputReq, totalProcessed, totalErrors, totalLag sql.NullInt64
	// NULL for any workflow written before the column existed and not yet
	// reached by the Init backfill.
	var createdAt sql.NullTime
	if err := row.Scan(&wf.ID, &wf.Name, &wf.VHost, &wf.Active, &wf.Status, &wf.WorkerID, &ownerID, &leaseUntil, &nodesJSON, &edgesJSON, &dlqSinkID, &deadLetters, &keyFieldsJSON, &prioritizeDLQ, &maxRetries, &retryInterval, &reconnectInterval, &dryRun, &schemaType, &schema, &retentionDays, &cron, &idleTimeout, &tier, &traceSampleRate, &dlqThreshold, &tagsJSON, &workspaceID, &traceRetention, &auditRetention, &cpuReq, &memReq, &throughputReq, &totalProcessed, &totalErrors, &totalLag, &onFailure, &haltJSON, &createdAt); err != nil {
		if err == sql.ErrNoRows {
			return storage.Workflow{}, storage.ErrNotFound
		}
		return storage.Workflow{}, err
	}
	if cpuReq.Valid {
		wf.CPURequest = cpuReq.Float64
	}
	if memReq.Valid {
		wf.MemoryRequest = memReq.Float64
	}
	if throughputReq.Valid {
		wf.ThroughputRequest = int(throughputReq.Int64)
	}
	if totalProcessed.Valid {
		wf.TotalProcessed = uint64(totalProcessed.Int64)
	}
	if totalErrors.Valid {
		wf.TotalErrors = uint64(totalErrors.Int64)
	}
	if totalLag.Valid {
		wf.TotalLag = uint64(totalLag.Int64)
	}
	if createdAt.Valid {
		wf.CreatedAt = createdAt.Time
	}
	if traceRetention.Valid {
		wf.TraceRetention = traceRetention.String
	}
	if auditRetention.Valid {
		wf.AuditRetention = auditRetention.String
	}
	if workspaceID.Valid {
		wf.WorkspaceID = workspaceID.String
	}
	if dryRun.Valid {
		wf.DryRun = dryRun.Bool
	}
	if traceSampleRate.Valid {
		wf.TraceSampleRate = traceSampleRate.Float64
	}
	if ownerID.Valid {
		wf.OwnerID = ownerID.String
	}
	if leaseUntil.Valid {
		t := leaseUntil.Time
		wf.LeaseUntil = &t
	}
	// A dead-letter sink named by an earlier release keeps dead letters on.
	wf.DeadLetters = deadLetters.Bool || (dlqSinkID.Valid && dlqSinkID.String != "")
	wf.DeadLetterKeyFields = parseDeadLetterKeyFields(keyFieldsJSON)
	wf.OnFailure, wf.Halt = onFailure.String, decodeWorkflowHalt(haltJSON)
	if prioritizeDLQ.Valid {
		wf.PrioritizeDLQ = prioritizeDLQ.Bool
	}
	if maxRetries.Valid {
		wf.MaxRetries = int(maxRetries.Int64)
	}
	if dlqThreshold.Valid {
		wf.DLQThreshold = int(dlqThreshold.Int64)
	}
	if retryInterval.Valid {
		wf.RetryInterval = retryInterval.String
	}
	if reconnectInterval.Valid {
		wf.ReconnectInterval = reconnectInterval.String
	}
	if schemaType.Valid {
		wf.SchemaType = schemaType.String
	}
	if schema.Valid {
		wf.Schema = schema.String
	}
	if cron.Valid {
		wf.Cron = cron.String
	}
	if idleTimeout.Valid {
		wf.IdleTimeout = idleTimeout.String
	}
	if tier.Valid {
		wf.Tier = storage.WorkflowTier(tier.String)
	}
	if retentionDays.Valid {
		val := int(retentionDays.Int64)
		wf.RetentionDays = &val
	}
	if nodesJSON.Valid && nodesJSON.String != "" {
		json.Unmarshal([]byte(nodesJSON.String), &wf.Nodes)
		wf.Nodes, _ = nodeclean.Nodes(wf.Nodes)
	}
	if edgesJSON.Valid && edgesJSON.String != "" {
		json.Unmarshal([]byte(edgesJSON.String), &wf.Edges)
	}
	if tagsJSON.Valid && tagsJSON.String != "" {
		json.Unmarshal([]byte(tagsJSON.String), &wf.Tags)
	}
	return wf, nil
}

// AcquireWorkflowLease attempts to acquire or re-acquire a workflow lease.
// It succeeds if the workflow is unowned, expired, or already owned by this owner.
func (s *sqlStorage) AcquireWorkflowLease(ctx context.Context, workflowID, ownerID string, ttlSeconds int) (bool, error) {
	if ttlSeconds <= 0 {
		ttlSeconds = 30
	}
	now := time.Now().UTC()
	until := now.Add(time.Duration(ttlSeconds) * time.Second)
	var res sql.Result
	exec := func() error {
		var e error
		res, e = s.exec(ctx,
			s.queries.get(QueryAcquireLease),
			ownerID, until, workflowID, now, ownerID,
		)
		return e
	}
	if err := s.execWithRetry(ctx, exec); err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// RenewWorkflowLease extends an existing lease only if owned by ownerID and not yet expired.
func (s *sqlStorage) RenewWorkflowLease(ctx context.Context, workflowID, ownerID string, ttlSeconds int) (bool, error) {
	if ttlSeconds <= 0 {
		ttlSeconds = 30
	}
	now := time.Now().UTC()
	until := now.Add(time.Duration(ttlSeconds) * time.Second)
	var res sql.Result
	exec := func() error {
		var e error
		res, e = s.exec(ctx,
			s.queries.get(QueryRenewLease),
			until, workflowID, ownerID, now,
		)
		return e
	}
	if err := s.execWithRetry(ctx, exec); err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// ReleaseWorkflowLease clears ownership if owned by ownerID.
func (s *sqlStorage) ReleaseWorkflowLease(ctx context.Context, workflowID, ownerID string) error {
	exec := func() error {
		_, e := s.exec(ctx,
			s.queries.get(QueryReleaseLease),
			workflowID, ownerID,
		)
		return e
	}
	return s.execWithRetry(ctx, exec)
}

func (s *sqlStorage) ListWorkers(ctx context.Context, filter storage.CommonFilter) ([]storage.Worker, int, error) {
	baseQuery := s.queries.get(QueryListWorkers)
	countQuery := s.queries.get(QueryCountWorkers)
	var args []any
	var where []string

	if filter.Search != "" {
		clause, searchArgs := caseInsensitiveSearch(filter.Search, storage.WorkerSearchFields...)
		where = append(where, clause)
		args = append(args, searchArgs...)
	}

	if len(where) > 0 {
		baseQuery += " WHERE " + strings.Join(where, " AND ")
		countQuery += " WHERE " + strings.Join(where, " AND ")
	}

	var total int
	if err := s.queryRow(ctx, countQuery, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	// Newest first, and id to break ties, because LIMIT/OFFSET below slices
	// whatever order this produces. See ListWorkflows.
	baseQuery += " ORDER BY created_at DESC, id DESC"

	if filter.Limit > 0 {
		baseQuery += " LIMIT ?"
		args = append(args, filter.Limit)
		if filter.Page > 0 {
			baseQuery += " OFFSET ?"
			args = append(args, (filter.Page-1)*filter.Limit)
		}
	}

	rows, err := s.query(ctx, baseQuery, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	workers := []storage.Worker{}
	for rows.Next() {
		var w storage.Worker
		var token sql.NullString
		var lastSeen sql.NullTime
		var res workerResourceScan
		// NULL for any row written before the column existed and not yet
		// reached by the Init backfill.
		var createdAt sql.NullTime
		if err := rows.Scan(append([]any{&w.ID, &w.Name, &w.Host, &w.Port, &w.Description, &token, &lastSeen},
			append(res.dest(), &createdAt)...)...); err != nil {
			return nil, 0, err
		}
		if token.Valid {
			w.Token = token.String
		}
		if lastSeen.Valid {
			w.LastSeen = &lastSeen.Time
		}
		w.WorkerResources = res.resources()
		if createdAt.Valid {
			w.CreatedAt = createdAt.Time
		}
		workers = append(workers, w)
	}
	return workers, total, nil
}

func (s *sqlStorage) CreateWorker(ctx context.Context, worker storage.Worker) error {
	// Ensure ID and token are set to sane defaults when missing to simplify setup
	if worker.ID == "" {
		worker.ID = uuid.New().String()
	}
	if worker.Token == "" {
		worker.Token = uuid.New().String()
	}
	// The list sorts on this, so every row needs one; a caller that supplies one
	// — a backup being restored — keeps it. See CreateWorkflow.
	if worker.CreatedAt.IsZero() {
		worker.CreatedAt = time.Now()
	}
	args := []any{worker.ID, worker.Name, worker.Host, worker.Port, worker.Description, worker.Token, worker.LastSeen}
	args = append(args, workerResourceArgs(worker.WorkerResources)...)
	args = append(args, worker.CreatedAt)
	_, err := s.exec(ctx, s.queries.get(QueryCreateWorker), args...)
	return err
}

func (s *sqlStorage) UpdateWorker(ctx context.Context, worker storage.Worker) error {
	args := []any{worker.Name, worker.Host, worker.Port, worker.Description, worker.Token, worker.LastSeen}
	args = append(args, workerResourceArgs(worker.WorkerResources)...)
	args = append(args, worker.ID)
	_, err := s.exec(ctx, s.queries.get(QueryUpdateWorker), args...)
	return err
}

func (s *sqlStorage) UpdateWorkerHeartbeat(ctx context.Context, id string, res storage.WorkerResources) error {
	args := append([]any{time.Now()}, workerResourceArgs(res)...)
	args = append(args, id)
	_, err := s.exec(ctx, s.queries.get(QueryUpdateHeartbeat), args...)
	return err
}

func (s *sqlStorage) DeleteWorker(ctx context.Context, id string) error {
	_, err := s.exec(ctx, s.queries.get(QueryDeleteWorker), id)
	return err
}

func (s *sqlStorage) GetWorker(ctx context.Context, id string) (storage.Worker, error) {
	var w storage.Worker
	var token sql.NullString
	var lastSeen sql.NullTime
	var res workerResourceScan
	// NULL for any row written before the column existed and not yet
	// reached by the Init backfill.
	var createdAt sql.NullTime
	err := s.queryRow(ctx, s.queries.get(QueryGetWorker), id).
		Scan(append([]any{&w.ID, &w.Name, &w.Host, &w.Port, &w.Description, &token, &lastSeen},
			append(res.dest(), &createdAt)...)...)
	if err == sql.ErrNoRows {
		return storage.Worker{}, storage.ErrNotFound
	}
	if err != nil {
		return w, err
	}
	if token.Valid {
		w.Token = token.String
	}
	if lastSeen.Valid {
		w.LastSeen = &lastSeen.Time
	}
	w.WorkerResources = res.resources()
	if createdAt.Valid {
		w.CreatedAt = createdAt.Time
	}
	return w, nil
}

func (s *sqlStorage) ListLogs(ctx context.Context, filter storage.LogFilter) ([]storage.Log, int, error) {
	where := " WHERE 1=1"
	var args []any

	// Time bounds (if provided)
	if !filter.Since.IsZero() {
		where += " AND timestamp >= ?"
		args = append(args, filter.Since)
	}
	if !filter.Until.IsZero() {
		where += " AND timestamp < ?"
		args = append(args, filter.Until)
	}

	if filter.SourceID != "" {
		where += " AND source_id = ?"
		args = append(args, filter.SourceID)
	}
	if filter.SinkID != "" {
		where += " AND sink_id = ?"
		args = append(args, filter.SinkID)
	}
	if filter.WorkflowID != "" {
		where += " AND workflow_id = ?"
		args = append(args, filter.WorkflowID)
	}
	if filter.WithoutWorkflow {
		where += " AND workflow_id IS NULL"
	}
	if filter.Level != "" {
		where += " AND level = ?"
		args = append(args, filter.Level)
	}
	if filter.Action != "" {
		where += " AND action = ?"
		args = append(args, filter.Action)
	}
	if filter.Search != "" {
		// storage.LogSearchFields omits the data payload on purpose; see there.
		clause, searchArgs := caseInsensitiveSearch(filter.Search, storage.LogSearchFields...)
		where += " AND " + clause
		args = append(args, searchArgs...)
	}

	var total int
	countQuery := s.queries.get(QueryCountLogs) + where
	if err := s.queryRow(ctx, countQuery, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	querySuffix := where + " ORDER BY timestamp DESC"

	if filter.Limit > 0 {
		querySuffix += " LIMIT ?"
		args = append(args, filter.Limit)
		if filter.Page > 0 {
			querySuffix += " OFFSET ?"
			args = append(args, (filter.Page-1)*filter.Limit)
		}
	} else {
		querySuffix += " LIMIT 100"
	}

	query := s.queries.get(QueryListLogs) + querySuffix
	rows, err := s.query(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	logs := []storage.Log{}
	for rows.Next() {
		var l storage.Log
		var action, sourceID, sinkID, workflowID, userID, username, data sql.NullString
		if err := rows.Scan(&l.ID, &l.Timestamp, &l.Level, &l.Message, &action, &sourceID, &sinkID, &workflowID, &userID, &username, &data); err != nil {
			return nil, 0, err
		}
		if action.Valid {
			l.Action = action.String
		}
		if sourceID.Valid {
			l.SourceID = sourceID.String
		}
		if sinkID.Valid {
			l.SinkID = sinkID.String
		}
		if workflowID.Valid {
			l.WorkflowID = workflowID.String
		}
		if userID.Valid {
			l.UserID = userID.String
		}
		if username.Valid {
			l.Username = username.String
		}
		if data.Valid {
			l.Data = data.String
		}
		logs = append(logs, l)
	}
	return logs, total, nil
}

func (s *sqlStorage) CreateLog(ctx context.Context, l storage.Log) error {
	if l.ID == "" {
		l.ID = uuid.New().String()
	}
	if l.Timestamp.IsZero() {
		l.Timestamp = time.Now()
	}

	exec := func() error {
		_, e := s.exec(ctx, s.queries.get(QueryCreateLog),
			l.ID, l.Timestamp, l.Level, l.Message,
			sql.NullString{String: l.Action, Valid: l.Action != ""},
			sql.NullString{String: l.SourceID, Valid: l.SourceID != ""},
			sql.NullString{String: l.SinkID, Valid: l.SinkID != ""},
			sql.NullString{String: l.WorkflowID, Valid: l.WorkflowID != ""},
			sql.NullString{String: l.UserID, Valid: l.UserID != ""},
			sql.NullString{String: l.Username, Valid: l.Username != ""},
			sql.NullString{String: l.Data, Valid: l.Data != ""},
		)
		return e
	}
	return s.execWithRetry(ctx, exec)
}

func (s *sqlStorage) CreateLogs(ctx context.Context, logs []storage.Log) error {
	if len(logs) == 0 {
		return nil
	}

	exec := func() error {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()

		// Rebind placeholders for the driver, exactly as s.exec does on the
		// single-log path. Preparing the raw query here sent Postgres a
		// statement full of '?' and every batch failed with a syntax error —
		// discarded by the caller, so a workflow's whole log history vanished
		// with nothing anywhere to say so. This is the only path the engine's
		// logger uses.
		stmt, err := tx.PrepareContext(ctx, s.prepareQuery(s.queries.get(QueryCreateLog)))
		if err != nil {
			return err
		}
		defer stmt.Close()

		for _, l := range logs {
			if l.ID == "" {
				l.ID = uuid.New().String()
			}
			if l.Timestamp.IsZero() {
				l.Timestamp = time.Now()
			}

			_, err = stmt.ExecContext(ctx,
				l.ID, l.Timestamp, l.Level, l.Message,
				sql.NullString{String: l.Action, Valid: l.Action != ""},
				sql.NullString{String: l.SourceID, Valid: l.SourceID != ""},
				sql.NullString{String: l.SinkID, Valid: l.SinkID != ""},
				sql.NullString{String: l.WorkflowID, Valid: l.WorkflowID != ""},
				sql.NullString{String: l.UserID, Valid: l.UserID != ""},
				sql.NullString{String: l.Username, Valid: l.Username != ""},
				sql.NullString{String: l.Data, Valid: l.Data != ""},
			)
			if err != nil {
				return err
			}
		}
		return tx.Commit()
	}
	return s.execWithRetry(ctx, exec)
}

func (s *sqlStorage) DeleteLogs(ctx context.Context, filter storage.LogFilter) error {
	query := s.queries.get(QueryDeleteLogs) + " WHERE 1=1"
	var args []any

	if filter.SourceID != "" {
		query += " AND source_id = ?"
		args = append(args, filter.SourceID)
	}
	if filter.SinkID != "" {
		query += " AND sink_id = ?"
		args = append(args, filter.SinkID)
	}
	if filter.WorkflowID != "" {
		query += " AND workflow_id = ?"
		args = append(args, filter.WorkflowID)
	}
	if filter.WithoutWorkflow {
		query += " AND workflow_id IS NULL"
	}
	if filter.Level != "" {
		query += " AND level = ?"
		args = append(args, filter.Level)
	}
	if filter.Action != "" {
		query += " AND action = ?"
		args = append(args, filter.Action)
	}
	if !filter.Since.IsZero() {
		query += " AND timestamp >= ?"
		args = append(args, filter.Since)
	}
	if !filter.Until.IsZero() {
		query += " AND timestamp < ?"
		args = append(args, filter.Until)
	}

	exec := func() error {
		_, e := s.exec(ctx, query, args...)
		return e
	}
	return s.execWithRetry(ctx, exec)
}

func (s *sqlStorage) PurgeLogs(ctx context.Context, before time.Time) error {
	query := s.queries.get(QueryDeleteLogs) + " WHERE timestamp < ?"
	exec := func() error {
		_, e := s.exec(ctx, query, before)
		return e
	}
	return s.execWithRetry(ctx, exec)
}

func (s *sqlStorage) GetSetting(ctx context.Context, key string) (string, error) {
	var value sql.NullString
	err := s.queryRow(ctx, s.queries.get(QueryGetSetting), key).Scan(&value)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return value.String, err
}

func (s *sqlStorage) UpdateNodeState(ctx context.Context, workflowID, nodeID string, state any) error {
	stateJSON, err := json.Marshal(state)
	if err != nil {
		return err
	}

	query := s.queries.get(QueryUpdateNodeState)

	// See saveSetting: through s.exec so the placeholders match the driver.
	// sqlserver has no QueryUpdateNodeState override, so it was reaching the
	// database with `?`.
	_, err = s.exec(ctx, query, workflowID, nodeID, string(stateJSON))
	return err
}

func (s *sqlStorage) GetNodeStates(ctx context.Context, workflowID string) (map[string]any, error) {
	rows, err := s.query(ctx, "SELECT node_id, state FROM workflow_node_states WHERE workflow_id = ?", workflowID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	states := make(map[string]any)
	for rows.Next() {
		var nodeID string
		var stateJSON sql.NullString
		if err := rows.Scan(&nodeID, &stateJSON); err != nil {
			return nil, err
		}

		var state any
		if stateJSON.Valid && stateJSON.String != "" {
			if err := json.Unmarshal([]byte(stateJSON.String), &state); err != nil {
				return nil, err
			}
		}
		states[nodeID] = state
	}
	return states, nil
}

func (s *sqlStorage) SaveSetting(ctx context.Context, key string, value string) error {
	query := s.queries.get(QuerySaveSetting)
	exec := func() error {
		_, e := s.exec(ctx, query, key, value)
		return e
	}
	return s.execWithRetry(ctx, exec)
}

func (s *sqlStorage) CreateAuditLog(ctx context.Context, log storage.AuditLog) error {
	if log.ID == "" {
		log.ID = uuid.NewString()
	}
	if log.Timestamp.IsZero() {
		log.Timestamp = time.Now()
	}
	exec := func() error {
		_, err := s.exec(ctx, s.queries.get(QueryCreateAuditLog),
			log.ID, log.Timestamp, log.UserID, log.Username, log.Action, log.EntityType, log.EntityID, log.Payload, log.IP, log.VHost)
		return err
	}
	return s.execWithRetry(ctx, exec)
}

func (s *sqlStorage) PurgeAuditLogs(ctx context.Context, before time.Time) error {
	exec := func() error {
		_, err := s.exec(ctx, s.queries.get(QueryPurgeAuditLogs), before)
		return err
	}
	return s.execWithRetry(ctx, exec)
}

func (s *sqlStorage) PurgeMessageTraces(ctx context.Context, retention storage.TraceRetention) error {
	// Keep the window stocked while we are here. This is the only hourly hook
	// the storage layer gets, and a partition that does not exist by the time
	// its day arrives sends rows to DEFAULT.
	if err := s.ensureTracePartitions(ctx, time.Now().UTC()); err != nil {
		return err
	}

	// Whole expired days go by DROP TABLE: a catalogue change and an unlink,
	// rather than a range delete that rewrites every row into WAL and leaves
	// the space behind until VACUUM FULL.
	//
	// But only below the floor no live workflow still needs. A partition holds
	// every workflow's rows for that day, so dropping one on a single
	// workflow's cutoff destroys other workflows' traces — and unlike the
	// range delete, no amount of retention setting brings them back. When no
	// floor exists (a workflow keeps everything, or the caller could not
	// enumerate workflows) nothing is dropped and the deletes below still run.
	if floor, ok := retention.PartitionFloor(); ok {
		if _, err := s.dropTracePartitionsBefore(ctx, floor); err != nil {
			return err
		}
	}

	for workflowID, cutoff := range retention.Keep {
		if err := s.purgeWorkflowTraces(ctx, workflowID, cutoff); err != nil {
			return err
		}
	}

	return s.purgeOrphanTraces(ctx, retention)
}

// purgeWorkflowTraces trims one workflow to its own window.
func (s *sqlStorage) purgeWorkflowTraces(ctx context.Context, workflowID string, cutoff time.Time) error {
	return s.execWithRetry(ctx, func() error {
		// Steps first, then the parent rows that index them. In the other
		// order a crash between the two would leave the list advertising
		// traces whose steps are already gone, which reads as data loss
		// rather than as retention.
		if _, err := s.exec(ctx, s.queries.get(QueryPurgeWorkflowTraceSteps), workflowID, cutoff); err != nil {
			return err
		}
		_, err := s.exec(ctx, s.queries.get(QueryPurgeWorkflowTraceParents), workflowID, cutoff)
		return err
	})
}

// purgeOrphanTraces reclaims the traces of workflows that no longer exist.
//
// Nothing else does. DeleteWorkflow removes one row, so before this every
// workflow ever deleted left its traces behind for good — unreachable, because
// the viewer reaches a trace through its workflow, and unbounded, because no
// retention window is attached to a workflow that is gone.
//
// Deliberately silent unless the caller can prove it enumerated every
// workflow. It reads a paged list, and on a deployment with more workflows
// than one page, everything past the first page would look deleted.
func (s *sqlStorage) purgeOrphanTraces(ctx context.Context, retention storage.TraceRetention) error {
	if !retention.LiveIsComplete {
		return nil
	}
	present, err := s.traceWorkflowIDs(ctx)
	if err != nil {
		return err
	}
	gone, ok := retention.Orphans(present)
	if !ok {
		return nil
	}
	cutoff, bounded := retention.OrphanCutoff()
	for _, workflowID := range gone {
		if err := s.purgeOrphan(ctx, workflowID, cutoff, bounded); err != nil {
			return err
		}
	}
	return nil
}

// purgeOrphan removes a workflow's traces that are older than cutoff, or all
// of them when the sweep could not say when it read the workflow list.
func (s *sqlStorage) purgeOrphan(ctx context.Context, workflowID string, cutoff time.Time, bounded bool) error {
	if !bounded {
		return s.DeleteWorkflowMessageTraces(ctx, workflowID)
	}
	return s.purgeWorkflowTraces(ctx, workflowID, cutoff)
}

// traceWorkflowIDs lists the workflows that still have traces stored.
//
// From message_traces, not message_trace_steps: one row per message rather
// than one per node per message. The cost is that a trace written before the
// parent table existed has no row here and so is invisible to the orphan
// sweep — the same backlog the CHANGELOG's backfill note covers, and not worth
// scanning the largest table in the database hourly to catch.
func (s *sqlStorage) traceWorkflowIDs(ctx context.Context) ([]string, error) {
	rows, err := s.query(ctx, s.queries.get(QueryDistinctTraceWorkflows))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// DeleteWorkflowMessageTraces removes everything stored for one workflow.
//
// Called when a workflow is deleted, and by the orphan sweep for one that was
// deleted before this existed. Not part of DeleteWorkflow: traces live in the
// log store, which SetLogStorage may point at a different database from the
// one holding workflows, so the cascade has to be driven from a caller that
// knows both.
func (s *sqlStorage) DeleteWorkflowMessageTraces(ctx context.Context, workflowID string) error {
	return s.execWithRetry(ctx, func() error {
		if _, err := s.exec(ctx, s.queries.get(QueryDeleteWorkflowTraceSteps), workflowID); err != nil {
			return err
		}
		_, err := s.exec(ctx, s.queries.get(QueryDeleteWorkflowTraceParents), workflowID)
		return err
	})
}

func (s *sqlStorage) CreateWebhookRequest(ctx context.Context, req storage.WebhookRequest) error {
	if req.ID == "" {
		req.ID = uuid.NewString()
	}
	if req.Timestamp.IsZero() {
		req.Timestamp = time.Now()
	}

	headersJSON, _ := json.Marshal(req.Headers)

	exec := func() error {
		_, err := s.exec(ctx, s.queries.get(QueryCreateWebhookRequest),
			req.ID, req.Timestamp, req.Path, req.Method, string(headersJSON), req.Body)
		if err != nil {
			return err
		}

		// Keep only last 50 requests per path to satisfy "last N" requirement
		_, err = s.exec(ctx, `DELETE FROM webhook_requests 
			WHERE path = ? AND id NOT IN (
				SELECT id FROM webhook_requests 
				WHERE path = ? 
				ORDER BY timestamp DESC 
				LIMIT 50
			)`, req.Path, req.Path)
		return err
	}
	return s.execWithRetry(ctx, exec)
}

func (s *sqlStorage) ListWebhookRequests(ctx context.Context, filter storage.WebhookRequestFilter) ([]storage.WebhookRequest, int, error) {
	var args []any
	where := "1=1"
	if filter.Path != "" {
		where += " AND path = ?"
		args = append(args, filter.Path)
	}

	limit := filter.Limit
	if limit <= 0 {
		limit = 100
	}
	page := max(filter.Page, 1)
	offset := (page - 1) * limit

	countQuery := "SELECT COUNT(*) FROM webhook_requests WHERE " + where
	var total int
	err := s.queryRow(ctx, countQuery, args...).Scan(&total)
	if err != nil {
		return nil, 0, err
	}

	query := "SELECT id, timestamp, path, method, headers, body FROM webhook_requests WHERE " + where + " ORDER BY timestamp DESC LIMIT ? OFFSET ?"
	args = append(args, limit, offset)

	rows, err := s.query(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	requests := []storage.WebhookRequest{}
	for rows.Next() {
		var req storage.WebhookRequest
		var headersJSON string
		if err := rows.Scan(&req.ID, &req.Timestamp, &req.Path, &req.Method, &headersJSON, &req.Body); err != nil {
			return nil, 0, err
		}
		_ = json.Unmarshal([]byte(headersJSON), &req.Headers)
		requests = append(requests, req)
	}

	return requests, total, nil
}

func (s *sqlStorage) GetWebhookRequest(ctx context.Context, id string) (storage.WebhookRequest, error) {
	var req storage.WebhookRequest
	var headersJSON string
	err := s.queryRow(ctx, s.queries.get(QueryGetWebhookRequest), id).Scan(&req.ID, &req.Timestamp, &req.Path, &req.Method, &headersJSON, &req.Body)
	if err != nil {
		return storage.WebhookRequest{}, err
	}
	_ = json.Unmarshal([]byte(headersJSON), &req.Headers)
	return req, nil
}

func (s *sqlStorage) DeleteWebhookRequests(ctx context.Context, filter storage.WebhookRequestFilter) error {
	var args []any
	where := "1=1"
	if filter.Path != "" {
		where += " AND path = ?"
		args = append(args, filter.Path)
	}

	exec := func() error {
		_, err := s.exec(ctx, "DELETE FROM webhook_requests WHERE "+where, args...)
		return err
	}
	return s.execWithRetry(ctx, exec)
}

func (s *sqlStorage) CreateFormSubmission(ctx context.Context, sub storage.FormSubmission) error {
	exec := func() error {
		_, err := s.exec(ctx, s.queries.get(QueryCreateFormSubmission),
			sub.ID, sub.Timestamp, sub.Path, sub.Data, sub.Status)
		return err
	}
	return s.execWithRetry(ctx, exec)
}

func (s *sqlStorage) ListFormSubmissions(ctx context.Context, filter storage.FormSubmissionFilter) ([]storage.FormSubmission, int, error) {
	baseQuery := s.queries.get(QueryListFormSubmissions)
	countQuery := s.queries.get(QueryCountFormSubmissions)
	var args []any
	where := "1=1"

	if filter.Path != "" {
		where += " AND path = ?"
		args = append(args, filter.Path)
	}
	if filter.Status != "" {
		where += " AND status = ?"
		args = append(args, filter.Status)
	}

	baseQuery += " WHERE " + where
	countQuery += " WHERE " + where

	var total int
	err := s.queryRow(ctx, countQuery, args...).Scan(&total)
	if err != nil {
		return nil, 0, err
	}

	baseQuery += " ORDER BY timestamp ASC"
	if filter.Limit > 0 {
		offset := max((filter.Page-1)*filter.Limit, 0)
		baseQuery += fmt.Sprintf(" LIMIT %d OFFSET %d", filter.Limit, offset)
	}

	rows, err := s.query(ctx, baseQuery, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var submissions []storage.FormSubmission
	for rows.Next() {
		var sub storage.FormSubmission
		if err := rows.Scan(&sub.ID, &sub.Timestamp, &sub.Path, &sub.Data, &sub.Status); err != nil {
			return nil, 0, err
		}
		submissions = append(submissions, sub)
	}
	return submissions, total, nil
}

func (s *sqlStorage) GetFormSubmission(ctx context.Context, id string) (storage.FormSubmission, error) {
	var sub storage.FormSubmission
	err := s.queryRow(ctx, s.queries.get(QueryGetFormSubmission), id).Scan(&sub.ID, &sub.Timestamp, &sub.Path, &sub.Data, &sub.Status)
	return sub, err
}

func (s *sqlStorage) UpdateFormSubmissionStatus(ctx context.Context, id string, status string) error {
	exec := func() error {
		_, err := s.exec(ctx, s.queries.get(QueryUpdateFormSubmissionStatus), status, id)
		return err
	}
	return s.execWithRetry(ctx, exec)
}

func (s *sqlStorage) DeleteFormSubmissions(ctx context.Context, filter storage.FormSubmissionFilter) error {
	var args []any
	where := "1=1"
	if filter.Path != "" {
		where += " AND path = ?"
		args = append(args, filter.Path)
	}
	if filter.Status != "" {
		where += " AND status = ?"
		args = append(args, filter.Status)
	}

	exec := func() error {
		_, err := s.exec(ctx, "DELETE FROM form_submissions WHERE "+where, args...)
		return err
	}
	return s.execWithRetry(ctx, exec)
}

func (s *sqlStorage) ListAuditLogs(ctx context.Context, filter storage.AuditFilter) ([]storage.AuditLog, int, error) {
	baseQuery := "SELECT id, timestamp, user_id, username, action, entity_type, entity_id, payload, ip, vhost FROM audit_logs"
	countQuery := "SELECT COUNT(*) FROM audit_logs"
	var args []any
	var where []string

	if filter.Search != "" {
		clause, searchArgs := caseInsensitiveSearch(filter.Search, storage.AuditLogSearchFields...)
		where = append(where, clause)
		args = append(args, searchArgs...)
	}
	if filter.VHost != "" {
		where = append(where, "vhost = ?")
		args = append(args, filter.VHost)
	}
	if filter.UserID != "" {
		where = append(where, "user_id = ?")
		args = append(args, filter.UserID)
	}
	if filter.EntityType != "" {
		where = append(where, "entity_type = ?")
		args = append(args, filter.EntityType)
	}
	if filter.EntityID != "" {
		where = append(where, "entity_id = ?")
		args = append(args, filter.EntityID)
	}
	if filter.Action != "" {
		where = append(where, "action = ?")
		args = append(args, filter.Action)
	}
	if filter.From != nil {
		where = append(where, "timestamp >= ?")
		args = append(args, *filter.From)
	}
	if filter.To != nil {
		where = append(where, "timestamp <= ?")
		args = append(args, *filter.To)
	}

	if len(where) > 0 {
		baseQuery += " WHERE " + strings.Join(where, " AND ")
		countQuery += " WHERE " + strings.Join(where, " AND ")
	}

	var total int
	if err := s.queryRow(ctx, countQuery, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	baseQuery += " ORDER BY timestamp DESC"

	if filter.Limit > 0 {
		baseQuery += " LIMIT ?"
		args = append(args, filter.Limit)
		if filter.Page > 0 {
			baseQuery += " OFFSET ?"
			args = append(args, (filter.Page-1)*filter.Limit)
		}
	}

	rows, err := s.query(ctx, baseQuery, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	logs := []storage.AuditLog{}
	for rows.Next() {
		var log storage.AuditLog
		var payload, ip, vhost sql.NullString
		if err := rows.Scan(&log.ID, &log.Timestamp, &log.UserID, &log.Username, &log.Action, &log.EntityType, &log.EntityID, &payload, &ip, &vhost); err != nil {
			return nil, 0, err
		}
		log.VHost = vhost.String
		if payload.Valid {
			log.Payload = payload.String
		}
		if ip.Valid {
			log.IP = ip.String
		}
		logs = append(logs, log)
	}
	return logs, total, nil
}

func (s *sqlStorage) ListSchemas(ctx context.Context, name string) ([]storage.Schema, error) {
	rows, err := s.query(ctx, s.queries.get(QueryListSchemas), name)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	schemas := []storage.Schema{}
	for rows.Next() {
		var sc storage.Schema
		if err := rows.Scan(&sc.ID, &sc.Name, &sc.Version, &sc.Type, &sc.Content, &sc.CreatedAt); err != nil {
			return nil, err
		}
		schemas = append(schemas, sc)
	}
	return schemas, nil
}

func (s *sqlStorage) ListAllSchemas(ctx context.Context) ([]storage.Schema, error) {
	rows, err := s.query(ctx, s.queries.get(QueryListAllSchemas))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	schemas := []storage.Schema{}
	for rows.Next() {
		var sc storage.Schema
		if err := rows.Scan(&sc.ID, &sc.Name, &sc.Version, &sc.Type, &sc.Content, &sc.CreatedAt); err != nil {
			return nil, err
		}
		schemas = append(schemas, sc)
	}
	return schemas, nil
}

func (s *sqlStorage) GetSchema(ctx context.Context, name string, version int) (storage.Schema, error) {
	var sc storage.Schema
	err := s.queryRow(ctx, s.queries.get(QueryGetSchema), name, version).Scan(&sc.ID, &sc.Name, &sc.Version, &sc.Type, &sc.Content, &sc.CreatedAt)
	if err == sql.ErrNoRows {
		return storage.Schema{}, fmt.Errorf("schema %s version %d not found", name, version)
	}
	return sc, err
}

func (s *sqlStorage) GetLatestSchema(ctx context.Context, name string) (storage.Schema, error) {
	var sc storage.Schema
	err := s.queryRow(ctx, s.queries.get(QueryGetLatestSchema), name).Scan(&sc.ID, &sc.Name, &sc.Version, &sc.Type, &sc.Content, &sc.CreatedAt)
	if err == sql.ErrNoRows {
		return storage.Schema{}, fmt.Errorf("schema %s not found", name)
	}
	return sc, err
}

func (s *sqlStorage) CreateSchema(ctx context.Context, sc storage.Schema) error {
	if sc.ID == "" {
		sc.ID = uuid.New().String()
	}
	if sc.CreatedAt.IsZero() {
		sc.CreatedAt = time.Now()
	}

	exec := func() error {
		_, err := s.exec(ctx, s.queries.get(QueryCreateSchema),
			sc.ID, sc.Name, sc.Version, sc.Type, sc.Content, sc.CreatedAt)
		return err
	}
	return s.execWithRetry(ctx, exec)
}

// defaultTraceMaxPayloadBytes bounds what one step may store.
//
// A trace is a diagnostic, not an archive, and without a ceiling a single
// oversized message writes an unbounded row into the largest table Hermod
// owns. Override with HERMOD_TRACE_MAX_PAYLOAD_BYTES.
const defaultTraceMaxPayloadBytes = 32 * 1024

func traceMaxPayloadBytes() int {
	if v := os.Getenv("HERMOD_TRACE_MAX_PAYLOAD_BYTES"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return defaultTraceMaxPayloadBytes
}

// capTracePayload replaces an oversized payload with a marker.
//
// The marker is itself valid JSON rather than a truncated prefix: the viewer
// unmarshals this column, and half a JSON document is not something it can
// render or a reader can interpret. Saying "there was 4 MB here" is more
// useful than 32 KB of a value with its closing brace missing.
func capTracePayload(b []byte) []byte {
	limit := traceMaxPayloadBytes()
	if len(b) <= limit {
		return b
	}
	return []byte(fmt.Sprintf(
		`{"_hermod_truncated":true,"_original_bytes":%d,"_limit_bytes":%d}`, len(b), limit))
}

func (s *sqlStorage) RecordTraceStep(ctx context.Context, workflowID, messageID string, step hermod.TraceStep) error {
	// Safety check: ensure we don't panic on invalid data during marshaling
	safeMarshal := func(v any) []byte {
		if v == nil {
			return []byte("null")
		}
		defer func() {
			if r := recover(); r != nil {
				// Fallback if marshaling panics (e.g. corrupted string headers)
			}
		}()
		b, err := json.Marshal(v)
		if err != nil {
			return []byte("{}")
		}
		return b
	}

	// Only After is stored. Before is the previous step's After, and keeping
	// both put the whole payload chain in the table twice.
	afterBytes := capTracePayload(safeMarshal(step.After))

	// And only one copy of it per message. Most steps of a trace carry a
	// payload some other step of the same message already carries — 66.6% of
	// payload bytes, measured — so a step whose content is already stored
	// records the hash alone and GetMessageTrace resolves it against the rows
	// it is already reading. Nothing is stored twice and nothing is joined.
	//
	// The cache decides, and it is allowed to be wrong in one direction only:
	// a miss stores another copy, a hit must never invent a reference. See
	// trace_payload.go.
	afterHash := storage.TracePayloadHash(afterBytes)
	carrier := !s.traceDedup.AlreadyStored(workflowID, messageID, afterHash)
	var afterBlob []byte
	if carrier {
		afterBlob = storage.EncodeTracePayload(afterBytes)
	}

	errCount := 0
	if step.Error != "" {
		errCount = 1
	}
	// NULL for a step that did not wait, which is nearly every step.
	var waitData any
	if step.Wait != nil {
		if b, err := json.Marshal(step.Wait); err == nil {
			waitData = string(b)
		}
	}

	// NULL for a step with no diagnosis, which is nearly every step.
	var diagData any
	if step.Diagnosis != nil {
		if b, err := json.Marshal(step.Diagnosis); err == nil {
			diagData = string(b)
		}
	}

	// NULL for a step that saw no screen, which is nearly every step.
	var picData any
	if len(step.Pictures) > 0 {
		if b, err := json.Marshal(step.Pictures); err == nil {
			picData = string(b)
		}
	}

	exec := func() error {
		if s.traceStepsKeepsLegacyID {
			// The column survived the narrowing and is NOT NULL, so it still
			// needs a value; nothing reads it.
			if _, err := s.exec(ctx, s.queries.get(QueryRecordTraceStepLegacyID),
				uuid.New().String(), messageID, workflowID, step.NodeID, step.Timestamp,
				step.Duration.Milliseconds(), afterHash, afterBlob, step.Error, waitData, diagData, picData); err != nil {
				return err
			}
		} else if _, err := s.exec(ctx, s.queries.get(QueryRecordTraceStep),
			messageID, workflowID, step.NodeID, step.Timestamp,
			step.Duration.Milliseconds(), afterHash, afterBlob, step.Error, waitData, diagData, picData); err != nil {
			return err
		}

		// The parent row is what the trace list reads. Written here rather than
		// derived later, because deriving it is the sequential scan this change
		// exists to remove.
		_, err := s.exec(ctx, s.queries.get(QueryUpsertMessageTrace),
			workflowID, messageID, step.Timestamp, step.Timestamp,
			step.Duration.Milliseconds(), errCount)
		return err
	}
	if err := s.execWithRetry(ctx, exec); err != nil {
		return err
	}
	// Only now. Recording the payload as stored before the insert lands would
	// let the next step reference bytes that never arrived.
	if carrier {
		s.traceDedup.MarkStored(workflowID, messageID, afterHash)
	}
	return nil
}

func (s *sqlStorage) GetMessageTrace(ctx context.Context, workflowID, messageID string) (storage.MessageTrace, error) {
	rows, err := s.query(ctx, s.queries.get(QueryGetMessageTrace), workflowID, messageID)
	if err != nil {
		return storage.MessageTrace{}, err
	}
	defer func() { _ = rows.Close() }()

	tr := storage.MessageTrace{MessageID: messageID, WorkflowID: workflowID}

	// Two passes, because a step's payload may live on any other step of the
	// same message and this query returns all of them. The first pass decodes
	// every row that carries bytes and indexes it by content hash; the second
	// hands that payload to the steps that only recorded the hash.
	//
	// No join and no second query: the rows needed to resolve a reference are
	// the rows already being read.
	refs := make([]string, 0, 16)
	carriers := make(map[string]map[string]any, 8)
	for rows.Next() {
		var step hermod.TraceStep
		var afterStr, errorStr, waitStr, diagStr, picStr sql.NullString
		var afterHash, afterBlob []byte
		var durationMs sql.NullInt64
		if err := rows.Scan(&step.NodeID, &step.Timestamp, &durationMs,
			&afterStr, &afterHash, &afterBlob, &errorStr, &waitStr, &diagStr, &picStr); err != nil {
			return storage.MessageTrace{}, err
		}
		if diagStr.Valid && diagStr.String != "" {
			var d hermod.Diagnosis
			if json.Unmarshal([]byte(diagStr.String), &d) == nil {
				step.Diagnosis = &d
			}
		}
		if picStr.Valid && picStr.String != "" {
			_ = json.Unmarshal([]byte(picStr.String), &step.Pictures)
		}
		if waitStr.Valid && waitStr.String != "" {
			var w hermod.StepWait
			if json.Unmarshal([]byte(waitStr.String), &w) == nil {
				step.Wait = &w
			}
		}
		if durationMs.Valid {
			step.Duration = time.Duration(durationMs.Int64) * time.Millisecond
		}
		step.Error = errorStr.String

		key := string(afterHash)
		switch {
		case len(afterBlob) > 0:
			if raw, err := storage.DecodeTracePayload(afterBlob); err == nil && len(raw) > 0 {
				_ = json.Unmarshal(raw, &step.After)
			}
		case afterStr.Valid && afterStr.String != "":
			// Written before payload dedup: the JSON is in the row itself.
			// Readable without a backfill, which is what keeps an upgrade from
			// having to rewrite the largest table in the database.
			_ = json.Unmarshal([]byte(afterStr.String), &step.After)
		}
		if key != "" && step.After != nil {
			carriers[key] = step.After
		}

		refs = append(refs, key)
		tr.Steps = append(tr.Steps, step)
	}
	if err := rows.Err(); err != nil {
		return storage.MessageTrace{}, err
	}

	for i := range tr.Steps {
		// A reference whose carrier is gone stays nil. The retention sweep
		// cuts on timestamp and a message spans a few milliseconds, so a cutoff
		// can land inside one and take the carrier while leaving a later step.
		// Absent is the honest answer; inheriting the neighbour's payload would
		// show one node's data under another node's name, which is the single
		// thing a trace viewer must never do.
		if tr.Steps[i].After == nil && refs[i] != "" {
			tr.Steps[i].After = carriers[refs[i]]
		}

		// Before is not stored: what entered this node is what left the one
		// before it. Reconstructing it here keeps the viewer's contract intact
		// while the table holds one copy of the payload instead of two. The
		// first step has no predecessor, so its Before stays nil — which is
		// honest, where the old column held the source's own input.
		if i > 0 {
			tr.Steps[i].Before = tr.Steps[i-1].After
		}
	}

	if len(tr.Steps) == 0 {
		return storage.MessageTrace{}, storage.ErrNotFound
	}
	tr.CreatedAt = tr.Steps[0].Timestamp
	tr.StepCount = len(tr.Steps)
	return tr, nil
}

// endOfTime stands in for "no cursor yet", the way beginningOfTime does for a
// zero `since`. A far-future bound keeps one query shape for the first page and
// every page after it.
var endOfTime = time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)

func (s *sqlStorage) ListMessageTraces(ctx context.Context, workflowID string, filter storage.TraceFilter) ([]storage.MessageTrace, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}

	// Keyset unless the caller insists on an offset. Both read one row per
	// message from message_traces rather than aggregating every step, which is
	// the whole point; the cursor additionally makes page 200 cost what page 1
	// does instead of reading and discarding everything before it.
	var rows *sql.Rows
	var err error
	if filter.Offset > 0 {
		rows, err = s.query(ctx, s.queries.get(QueryListMessageTracesOffset),
			workflowID, limit, filter.Offset)
	} else {
		before := filter.Before
		if before.IsZero() {
			before = endOfTime
		}
		rows, err = s.query(ctx, s.queries.get(QueryListMessageTracesKeyset),
			workflowID, before.UTC(), limit)
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	traces := []storage.MessageTrace{}
	for rows.Next() {
		tr := storage.MessageTrace{WorkflowID: workflowID}
		var startedAt any
		if err := rows.Scan(&tr.MessageID, &startedAt, &tr.DurationMs, &tr.StepCount, &tr.ErrorCount); err != nil {
			return nil, err
		}
		tr.CreatedAt = coerceTime(startedAt)
		traces = append(traces, tr)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return traces, nil
}

func coerceTime(v any) time.Time {
	switch t := v.(type) {
	case time.Time:
		return t
	case []byte:
		return parseTimeString(string(t))
	case string:
		return parseTimeString(t)
	default:
		return time.Time{}
	}
}

// parseTimeString parses the timestamp layouts emitted by the supported SQL drivers.
func parseTimeString(s string) time.Time {
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02 15:04:05.999999999Z07:00",
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05",
	}
	for _, layout := range layouts {
		if parsed, err := time.Parse(layout, s); err == nil {
			return parsed
		}
	}
	return time.Time{}
}

func (s *sqlStorage) CreateWorkflowVersion(ctx context.Context, v storage.WorkflowVersion) error {
	nodes, err := nodeclean.ForWrite(ctx, s, s.workflowVHost(ctx, v.WorkflowID), v.WorkflowID, v.Nodes)
	if err != nil {
		return err
	}
	nodesJSON, err := json.Marshal(nodes)
	if err != nil {
		return err
	}
	edgesJSON, err := json.Marshal(v.Edges)
	if err != nil {
		return err
	}

	_, err = s.exec(ctx, s.queries.get(QueryCreateWorkflowVersion),
		v.ID, v.WorkflowID, v.Version, string(nodesJSON), string(edgesJSON), v.Config, v.CreatedAt, v.CreatedBy, v.Message)
	return err
}

func (s *sqlStorage) ListWorkflowVersions(ctx context.Context, workflowID string) ([]storage.WorkflowVersion, error) {
	rows, err := s.query(ctx, s.queries.get(QueryListWorkflowVersions), workflowID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	versions := []storage.WorkflowVersion{}
	for rows.Next() {
		var v storage.WorkflowVersion
		var createdBy, message sql.NullString
		if err := rows.Scan(&v.ID, &v.WorkflowID, &v.Version, &v.CreatedAt, &createdBy, &message); err != nil {
			return nil, err
		}
		v.CreatedBy = createdBy.String
		v.Message = message.String
		versions = append(versions, v)
	}
	return versions, nil
}

func (s *sqlStorage) GetWorkflowVersion(ctx context.Context, workflowID string, version int) (storage.WorkflowVersion, error) {
	var v storage.WorkflowVersion
	var nodesStr, edgesStr, configStr, createdBy, message sql.NullString
	err := s.queryRow(ctx, s.queries.get(QueryGetWorkflowVersion), workflowID, version).Scan(
		&v.ID, &v.WorkflowID, &v.Version, &nodesStr, &edgesStr, &configStr, &v.CreatedAt, &createdBy, &message)
	if err != nil {
		if err == sql.ErrNoRows {
			return v, storage.ErrNotFound
		}
		return v, err
	}
	v.Config = configStr.String
	v.CreatedBy = createdBy.String
	v.Message = message.String
	if nodesStr.Valid && nodesStr.String != "" {
		_ = json.Unmarshal([]byte(nodesStr.String), &v.Nodes)
		v.Nodes, _ = nodeclean.Nodes(v.Nodes)
	}
	if edgesStr.Valid && edgesStr.String != "" {
		_ = json.Unmarshal([]byte(edgesStr.String), &v.Edges)
	}
	return v, nil
}

func (s *sqlStorage) CreateOutboxItem(ctx context.Context, item storage.OutboxItem) error {
	metaJSON, _ := json.Marshal(item.Metadata)
	exec := func() error {
		_, e := s.exec(ctx, s.queries.get(QueryCreateOutboxItem),
			item.ID, item.WorkflowID, item.SinkID, item.Payload, string(metaJSON), item.CreatedAt, item.Attempts, item.LastError, item.Status)
		return e
	}
	return s.execWithRetry(ctx, exec)
}

func (s *sqlStorage) ListOutboxItems(ctx context.Context, status string, limit int) ([]storage.OutboxItem, error) {
	rows, err := s.query(ctx, s.queries.get(QueryListOutboxItems), status, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []storage.OutboxItem{}
	for rows.Next() {
		var item storage.OutboxItem
		var lastError, metaStr sql.NullString
		if err := rows.Scan(&item.ID, &item.WorkflowID, &item.SinkID, &item.Payload, &metaStr, &item.CreatedAt, &item.Attempts, &lastError, &item.Status); err != nil {
			return nil, err
		}
		if lastError.Valid {
			item.LastError = lastError.String
		}
		if metaStr.Valid && metaStr.String != "" {
			_ = json.Unmarshal([]byte(metaStr.String), &item.Metadata)
		}
		items = append(items, item)
	}
	return items, nil
}

func (s *sqlStorage) DeleteOutboxItem(ctx context.Context, id string) error {
	exec := func() error {
		_, e := s.exec(ctx, s.queries.get(QueryDeleteOutboxItem), id)
		return e
	}
	return s.execWithRetry(ctx, exec)
}

func (s *sqlStorage) UpdateOutboxItem(ctx context.Context, item storage.OutboxItem) error {
	exec := func() error {
		_, e := s.exec(ctx, s.queries.get(QueryUpdateOutboxItem), item.Attempts, item.LastError, item.Status, item.ID)
		return e
	}
	return s.execWithRetry(ctx, exec)
}

func (s *sqlStorage) GetLineage(ctx context.Context) ([]storage.LineageEdge, error) {
	workflows, _, err := s.ListWorkflows(ctx, storage.CommonFilter{Limit: 1000})
	if err != nil {
		return nil, err
	}

	sources, _, err := s.ListSources(ctx, storage.CommonFilter{Limit: 1000})
	if err != nil {
		return nil, err
	}
	srcMap := make(map[string]storage.Source)
	for _, src := range sources {
		srcMap[src.ID] = src
	}

	sinks, _, err := s.ListSinks(ctx, storage.CommonFilter{Limit: 1000})
	if err != nil {
		return nil, err
	}
	snkMap := make(map[string]storage.Sink)
	for _, snk := range sinks {
		snkMap[snk.ID] = snk
	}

	lineage := []storage.LineageEdge{}
	for _, wf := range workflows {
		wfSources := []storage.Source{}
		wfSinks := []storage.Sink{}

		for _, node := range wf.Nodes {
			switch node.Type {
			case "source":
				if src, ok := srcMap[node.RefID]; ok {
					wfSources = append(wfSources, src)
				}
			case "sink":
				if snk, ok := snkMap[node.RefID]; ok {
					wfSinks = append(wfSinks, snk)
				}
			}
		}

		for _, src := range wfSources {
			for _, snk := range wfSinks {
				lineage = append(lineage, storage.LineageEdge{
					SourceID:     src.ID,
					SourceName:   src.Name,
					SourceType:   src.Type,
					SinkID:       snk.ID,
					SinkName:     snk.Name,
					SinkType:     snk.Type,
					WorkflowID:   wf.ID,
					WorkflowName: wf.Name,
				})
			}
		}
	}

	return lineage, nil
}

func (s *sqlStorage) ListPlugins(ctx context.Context) ([]storage.Plugin, error) {
	rows, err := s.query(ctx, s.queries.get(QueryListPlugins))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var plugins []storage.Plugin
	for rows.Next() {
		var p storage.Plugin
		var installedAt sql.NullTime
		// NULL for any row written before the column existed and not yet
		// reached by the Init backfill.
		var createdAt sql.NullTime
		if err := rows.Scan(&p.ID, &p.Name, &p.Description, &p.Author, &p.Stars, &p.Category, &p.Certified, &p.Type, &p.WasmURL, &p.Installed, &installedAt, &createdAt); err != nil {
			return nil, err
		}
		if installedAt.Valid {
			p.InstalledAt = &installedAt.Time
		}
		if createdAt.Valid {
			p.CreatedAt = createdAt.Time
		}
		plugins = append(plugins, p)
	}
	return plugins, nil
}

func (s *sqlStorage) GetPlugin(ctx context.Context, id string) (storage.Plugin, error) {
	var p storage.Plugin
	var installedAt sql.NullTime
	// NULL for any row written before the column existed and not yet
	// reached by the Init backfill.
	var createdAt sql.NullTime
	err := s.queryRow(ctx, s.queries.get(QueryGetPlugin), id).Scan(&p.ID, &p.Name, &p.Description, &p.Author, &p.Stars, &p.Category, &p.Certified, &p.Type, &p.WasmURL, &p.Installed, &installedAt, &createdAt)
	if err != nil {
		return p, err
	}
	if installedAt.Valid {
		p.InstalledAt = &installedAt.Time
	}
	if createdAt.Valid {
		p.CreatedAt = createdAt.Time
	}
	return p, nil
}

func (s *sqlStorage) InstallPlugin(ctx context.Context, id string) error {
	exec := func() error {
		res, e := s.exec(ctx, s.queries.get(QueryInstallPlugin), time.Now(), id)
		if e != nil {
			return e
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			return storage.ErrNotFound
		}
		return nil
	}
	return s.execWithRetry(ctx, exec)
}

func (s *sqlStorage) UninstallPlugin(ctx context.Context, id string) error {
	exec := func() error {
		res, e := s.exec(ctx, s.queries.get(QueryUninstallPlugin), id)
		if e != nil {
			return e
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			return storage.ErrNotFound
		}
		return nil
	}
	return s.execWithRetry(ctx, exec)
}

func (s *sqlStorage) ListApprovals(ctx context.Context, filter storage.ApprovalFilter) ([]storage.Approval, int, error) {
	query := s.queries.get(QueryListApprovals)
	countQuery := s.queries.get(QueryCountApprovals)

	var where []string
	var args []any

	if filter.WorkflowID != "" {
		where = append(where, "workflow_id = ?")
		args = append(args, filter.WorkflowID)
	}
	if filter.Status != "" {
		where = append(where, "status = ?")
		args = append(args, filter.Status)
	}
	if filter.VHosts != nil {
		vhosts := append(append([]string{}, storage.SharedVHosts...), filter.VHosts...)
		marks := strings.TrimSuffix(strings.Repeat("?, ", len(vhosts)), ", ")
		where = append(where, "workflow_id IN (SELECT id FROM workflows WHERE vhost IS NULL OR vhost IN ("+marks+"))")
		for _, v := range vhosts {
			args = append(args, v)
		}
	}

	if len(where) > 0 {
		w := " WHERE " + strings.Join(where, " AND ")
		query += w
		countQuery += w
	}

	query += " ORDER BY created_at DESC"
	if filter.Limit > 0 {
		query += fmt.Sprintf(" LIMIT %d OFFSET %d", filter.Limit, max(filter.Page-1, 0)*filter.Limit)
	}

	var total int
	err := s.queryRow(ctx, countQuery, args...).Scan(&total)
	if err != nil {
		return nil, 0, err
	}

	rows, err := s.query(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var approvals []storage.Approval
	for rows.Next() {
		var a storage.Approval
		var metadata, data, formDefinition, formData sql.NullString
		var processedAt sql.NullTime
		var processedBy, notes sql.NullString
		err := rows.Scan(&a.ID, &a.WorkflowID, &a.NodeID, &a.MessageID, &a.Payload, &metadata, &data, &formDefinition, &formData, &a.Status, &a.CreatedAt, &processedAt, &processedBy, &notes)
		if err != nil {
			return nil, 0, err
		}
		if metadata.Valid {
			_ = json.Unmarshal([]byte(metadata.String), &a.Metadata)
		}
		if data.Valid {
			_ = json.Unmarshal([]byte(data.String), &a.Data)
		}
		if formDefinition.Valid {
			_ = json.Unmarshal([]byte(formDefinition.String), &a.FormDefinition)
		}
		if formData.Valid {
			_ = json.Unmarshal([]byte(formData.String), &a.FormData)
		}
		if processedAt.Valid {
			a.ProcessedAt = &processedAt.Time
		}
		a.ProcessedBy = processedBy.String
		a.Notes = notes.String
		approvals = append(approvals, a)
	}
	return approvals, total, nil
}

func (s *sqlStorage) CreateApproval(ctx context.Context, app storage.Approval) error {
	metadata, _ := json.Marshal(app.Metadata)
	data, _ := json.Marshal(app.Data)
	formDefinition, _ := json.Marshal(app.FormDefinition)

	exec := func() error {
		_, err := s.exec(ctx, s.queries.get(QueryCreateApproval),
			app.ID, app.WorkflowID, app.NodeID, app.MessageID, app.Payload, string(metadata), string(data), string(formDefinition), app.Status, app.CreatedAt)
		return err
	}
	return s.execWithRetry(ctx, exec)
}

func (s *sqlStorage) GetApproval(ctx context.Context, id string) (storage.Approval, error) {
	var a storage.Approval
	var metadata, data, formDefinition, formData sql.NullString
	var processedAt sql.NullTime
	var processedBy, notes sql.NullString
	err := s.queryRow(ctx, s.queries.get(QueryGetApproval), id).Scan(
		&a.ID, &a.WorkflowID, &a.NodeID, &a.MessageID, &a.Payload, &metadata, &data, &formDefinition, &formData, &a.Status, &a.CreatedAt, &processedAt, &processedBy, &notes)
	if err != nil {
		if err == sql.ErrNoRows {
			return a, storage.ErrNotFound
		}
		return a, err
	}
	if metadata.Valid {
		_ = json.Unmarshal([]byte(metadata.String), &a.Metadata)
	}
	if data.Valid {
		_ = json.Unmarshal([]byte(data.String), &a.Data)
	}
	if formDefinition.Valid {
		_ = json.Unmarshal([]byte(formDefinition.String), &a.FormDefinition)
	}
	if formData.Valid {
		_ = json.Unmarshal([]byte(formData.String), &a.FormData)
	}
	if processedAt.Valid {
		a.ProcessedAt = &processedAt.Time
	}
	a.ProcessedBy = processedBy.String
	a.Notes = notes.String
	return a, nil
}

func (s *sqlStorage) CreateSuspendedMessage(ctx context.Context, m storage.SuspendedMessage) error {
	metadata, _ := json.Marshal(m.Metadata)
	data, _ := json.Marshal(m.Data)

	exec := func() error {
		_, err := s.exec(ctx, s.queries.get(QueryCreateSuspendedMessage),
			m.ID, m.WorkflowID, m.NodeID, m.Payload, string(metadata), string(data), m.ResumeAt, m.CreatedAt)
		return err
	}
	return s.execWithRetry(ctx, exec)
}

func (s *sqlStorage) ListSuspendedMessages(ctx context.Context, workflowID string, before time.Time) ([]storage.SuspendedMessage, error) {
	var query string
	var args []any
	if workflowID != "" {
		query = s.queries.get(QueryListSuspendedMessages) + " AND workflow_id = ?"
		args = []any{before, workflowID}
	} else {
		query = s.queries.get(QueryListSuspendedMessages)
		args = []any{before}
	}

	rows, err := s.query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var results []storage.SuspendedMessage
	for rows.Next() {
		var m storage.SuspendedMessage
		var metadata, data sql.NullString
		err := rows.Scan(&m.ID, &m.WorkflowID, &m.NodeID, &m.Payload, &metadata, &data, &m.ResumeAt, &m.CreatedAt)
		if err != nil {
			return nil, err
		}
		if metadata.Valid {
			_ = json.Unmarshal([]byte(metadata.String), &m.Metadata)
		}
		if data.Valid {
			_ = json.Unmarshal([]byte(data.String), &m.Data)
		}
		results = append(results, m)
	}
	return results, nil
}

func (s *sqlStorage) DeleteSuspendedMessage(ctx context.Context, id string) error {
	exec := func() error {
		_, err := s.exec(ctx, s.queries.get(QueryDeleteSuspendedMessage), id)
		return err
	}
	return s.execWithRetry(ctx, exec)
}

func (s *sqlStorage) UpdateApprovalStatus(ctx context.Context, id string, status string, processedBy string, notes string, formData map[string]any) error {
	formDataBytes, _ := json.Marshal(formData)
	exec := func() error {
		// The update only matches a pending approval, so of two decisions that
		// arrive together exactly one wins and resumes the workflow.
		res, err := s.exec(ctx, s.queries.get(QueryUpdateApprovalStatus), status, time.Now(), processedBy, notes, string(formDataBytes), id)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			if _, err := s.GetApproval(ctx, id); err != nil {
				return err
			}
			return storage.ErrApprovalDecided
		}
		return nil
	}
	return s.execWithRetry(ctx, exec)
}

func (s *sqlStorage) DeleteApproval(ctx context.Context, id string) error {
	exec := func() error {
		res, err := s.exec(ctx, s.queries.get(QueryDeleteApproval), id)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			return storage.ErrNotFound
		}
		return nil
	}
	return s.execWithRetry(ctx, exec)
}

func (s *sqlStorage) GetDashboardStats(ctx context.Context, vhost string) (storage.DashboardStats, error) {
	var stats storage.DashboardStats

	// Workflows Stats
	wfQuery := "SELECT COUNT(*), SUM(COALESCE(total_processed, 0)), SUM(COALESCE(total_errors, 0)), SUM(COALESCE(total_lag, 0)), " +
		"SUM(CASE WHEN status = 'running' THEN 1 ELSE 0 END), " +
		"SUM(CASE WHEN status IN ('failed', 'error') OR status LIKE 'error:%' THEN 1 ELSE 0 END) " +
		"FROM workflows"
	wfArgs := []any{}
	if vhost != "" && vhost != "all" {
		wfQuery += " WHERE vhost = ?"
		wfArgs = append(wfArgs, vhost)
	}

	var totalProcessed, totalErrors, totalLag sql.NullInt64
	var activeWf, failedWf sql.NullInt64
	err := s.queryRow(ctx, wfQuery, wfArgs...).Scan(&stats.TotalWorkflows, &totalProcessed, &totalErrors, &totalLag, &activeWf, &failedWf)
	if err != nil {
		return stats, err
	}
	stats.TotalProcessed = uint64(totalProcessed.Int64)
	stats.TotalErrors = uint64(totalErrors.Int64)
	stats.TotalLag = uint64(totalLag.Int64)
	stats.ActiveWorkflows = int(activeWf.Int64)
	stats.FailedWorkflows = int(failedWf.Int64)

	// Sources Stats
	srcQuery := "SELECT COUNT(*), SUM(CASE WHEN status = 'running' THEN 1 ELSE 0 END) FROM sources"
	srcArgs := []any{}
	if vhost != "" && vhost != "all" {
		srcQuery += " WHERE vhost = ?"
		srcArgs = append(srcArgs, vhost)
	}
	var activeSrc sql.NullInt64
	err = s.queryRow(ctx, srcQuery, srcArgs...).Scan(&stats.TotalSources, &activeSrc)
	if err != nil {
		return stats, err
	}
	stats.ActiveSources = int(activeSrc.Int64)

	// Sinks Stats
	snkQuery := "SELECT COUNT(*), SUM(CASE WHEN status = 'running' THEN 1 ELSE 0 END) FROM sinks"
	snkArgs := []any{}
	if vhost != "" && vhost != "all" {
		snkQuery += " WHERE vhost = ?"
		snkArgs = append(snkArgs, vhost)
	}
	var activeSnk sql.NullInt64
	err = s.queryRow(ctx, snkQuery, snkArgs...).Scan(&stats.TotalSinks, &activeSnk)
	if err != nil {
		return stats, err
	}
	stats.ActiveSinks = int(activeSnk.Int64)

	// Active workers, and the machines behind them.
	if err := s.readClusterResources(ctx, &stats); err != nil {
		return stats, err
	}

	return stats, nil
}

// beginningOfTime stands in for a zero `since`, which means "no lower bound".
//
// Passing time.Time{} straight through works on SQLite but is a year-1
// timestamp, which PostgreSQL accepts and MySQL's DATETIME rejects outright
// (its range starts at 1000-01-01). Substituting a concrete floor keeps one
// query shape across all three drivers instead of branching the SQL.
var beginningOfTime = time.Unix(0, 0).UTC()

func (s *sqlStorage) RecordDashboardSample(ctx context.Context, sample storage.DashboardSample) error {
	if sample.Timestamp.IsZero() {
		sample.Timestamp = time.Now().UTC()
	}
	// Truncated to the second: the sampler ticks every five, so anything finer
	// is noise that costs bytes in the row and again in the (vhost, timestamp)
	// index that covers every read. Measured over a week of one series in
	// SQLite, where the driver encodes a time.Time as text, dropping it is
	// 15.71 MB -> 14.08 MB.
	_, err := s.exec(ctx, s.queries.get(QueryRecordDashboardSample),
		storage.NormalizeVHost(sample.VHost),
		sample.Timestamp.UTC().Truncate(time.Second),
		sample.Throughput,
		int64(sample.TotalProcessed),
		int64(sample.TotalErrors),
		int64(sample.TotalLag),
		sample.ErrorRate,
		sample.AvgLatencyMs,
		sample.ActiveWorkflows,
		sample.ActiveWorkers,
	)
	return err
}

func (s *sqlStorage) GetDashboardHistory(ctx context.Context, vhost string, since time.Time, limit int) ([]storage.DashboardSample, error) {
	if limit <= 0 {
		limit = 500
	}
	if since.IsZero() {
		since = beginningOfTime
	}

	rows, err := s.query(ctx, s.queries.get(QueryGetDashboardHistory),
		storage.NormalizeVHost(vhost), since.UTC(), limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	// Read newest-first (so LIMIT keeps the recent end) then reverse, because
	// the chart plots left-to-right in time order.
	var results []storage.DashboardSample
	for rows.Next() {
		var smp storage.DashboardSample
		var processed, errCount, lag int64
		if err := rows.Scan(
			&smp.Timestamp, &smp.VHost, &smp.Throughput,
			&processed, &errCount, &lag,
			&smp.ErrorRate, &smp.AvgLatencyMs,
			&smp.ActiveWorkflows, &smp.ActiveWorkers,
		); err != nil {
			return nil, err
		}
		smp.TotalProcessed = uint64(processed)
		smp.TotalErrors = uint64(errCount)
		smp.TotalLag = uint64(lag)
		results = append(results, smp)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	slices.Reverse(results)
	return results, nil
}

func (s *sqlStorage) PurgeDashboardHistory(ctx context.Context, before time.Time) error {
	_, err := s.exec(ctx, s.queries.get(QueryPurgeDashboardHistory), before.UTC())
	return err
}

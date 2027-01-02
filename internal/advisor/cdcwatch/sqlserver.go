// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package cdcwatch

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// msInstance is one CDC capture instance: a table whose changes SQL Server
// copies into a change table.
type msInstance struct {
	Name   string
	Schema string
	Table  string
	// ChangeTableBytes is the change table's size; -1 when not readable.
	ChangeTableBytes int64
}

// msSnapshot is what was read from a SQL Server database.
type msSnapshot struct {
	CDCEnabled bool
	// LogReuseWait is sys.databases.log_reuse_wait_desc: REPLICATION means
	// the log is kept for CDC (or transactional replication).
	LogReuseWait string
	LogUsedBytes int64
	LogSizeBytes int64
	// JobKnown is false when msdb could not be read; JobExists and
	// JobRunning say nothing then.
	JobKnown   bool
	JobExists  bool
	JobRunning bool
	// RetentionMinutes is the cleanup job's retention; -1 when unknown.
	RetentionMinutes int
	Instances        []msInstance
	Limited          string
}

const msDatabaseSQL = `SELECT CAST(d.is_cdc_enabled AS bit), d.log_reuse_wait_desc,
	COALESCE((SELECT SUM(CAST(FILEPROPERTY(f.name, 'SpaceUsed') AS bigint)) * 8192 FROM sys.database_files f WHERE f.type = 1), -1),
	COALESCE((SELECT SUM(CAST(f.size AS bigint)) * 8192 FROM sys.database_files f WHERE f.type = 1), -1)
FROM sys.databases d WHERE d.database_id = DB_ID()`

const msInstancesSQL = `SELECT ct.capture_instance, OBJECT_SCHEMA_NAME(ct.source_object_id), OBJECT_NAME(ct.source_object_id),
	COALESCE((SELECT SUM(ps.used_page_count) FROM sys.dm_db_partition_stats ps WHERE ps.object_id = ct.object_id), -1)
FROM cdc.change_tables ct ORDER BY ct.capture_instance`

// Without VIEW DATABASE STATE the partition stats are refused; the names
// alone still tell which tables are captured.
const msInstancesNoSizeSQL = `SELECT ct.capture_instance, OBJECT_SCHEMA_NAME(ct.source_object_id), OBJECT_NAME(ct.source_object_id), -1
FROM cdc.change_tables ct ORDER BY ct.capture_instance`

// The capture job runs continuously; "running" is an activity row of the
// Agent's current session that has started and not stopped.
const msJobSQL = `SELECT
	(SELECT COUNT(*) FROM msdb.dbo.cdc_jobs WHERE database_id = DB_ID() AND job_type = N'capture'),
	(SELECT COUNT(*) FROM msdb.dbo.sysjobactivity a JOIN msdb.dbo.cdc_jobs c ON c.job_id = a.job_id
		WHERE c.database_id = DB_ID() AND c.job_type = N'capture'
		AND a.session_id = (SELECT MAX(session_id) FROM msdb.dbo.syssessions)
		AND a.start_execution_date IS NOT NULL AND a.stop_execution_date IS NULL),
	COALESCE((SELECT TOP 1 retention FROM msdb.dbo.cdc_jobs WHERE database_id = DB_ID() AND job_type = N'cleanup'), -1)`

func readSQLServer(ctx context.Context, db *sql.DB) (msSnapshot, error) {
	var s msSnapshot
	if err := db.QueryRowContext(ctx, msDatabaseSQL).Scan(&s.CDCEnabled, &s.LogReuseWait, &s.LogUsedBytes, &s.LogSizeBytes); err != nil {
		return s, fmt.Errorf("could not reach the database: %w", err)
	}
	if !s.CDCEnabled {
		return s, nil
	}
	var running, exists int
	if err := db.QueryRowContext(ctx, msJobSQL).Scan(&exists, &running, &s.RetentionMinutes); err == nil {
		s.JobKnown, s.JobExists, s.JobRunning = true, exists > 0, running > 0
	} else {
		s.RetentionMinutes = -1
		s.Limited = "Hermod could not read msdb, so it cannot tell whether the capture job runs. " +
			"Grant the login SELECT on msdb.dbo.cdc_jobs, msdb.dbo.sysjobactivity and msdb.dbo.syssessions."
	}
	inst, err := readInstances(ctx, db, msInstancesSQL)
	if err != nil {
		inst, err = readInstances(ctx, db, msInstancesNoSizeSQL)
	}
	if err != nil {
		return s, fmt.Errorf("read capture instances: %w", err)
	}
	s.Instances = inst
	return s, nil
}

func readInstances(ctx context.Context, db *sql.DB, query string) ([]msInstance, error) {
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []msInstance
	for rows.Next() {
		var in msInstance
		var pages int64
		if err := rows.Scan(&in.Name, &in.Schema, &in.Table, &pages); err != nil {
			return nil, err
		}
		in.ChangeTableBytes = -1
		if pages >= 0 {
			in.ChangeTableBytes = pages * 8192
		}
		out = append(out, in)
	}
	return out, rows.Err()
}

const startCaptureSQL = "EXEC sys.sp_cdc_start_job @job_type = N'capture';"

func assessSQLServer(s msSnapshot, in Input) Report {
	in = in.normalized()
	r := Report{Engine: EngineSQLServer, Limited: s.Limited}
	if !s.CDCEnabled {
		r.Notes = []string{"CDC is not enabled on this database, so nothing here keeps the log for a reader"}
		r.finish()
		return r
	}
	r.Holders = append(r.Holders, captureJob(s, in))
	for _, inst := range s.Instances {
		r.Holders = append(r.Holders, captureInstance(inst, in))
	}
	r.Notes = msNotes(s)
	r.finish()
	return r
}

func msNotes(s msSnapshot) []string {
	notes := []string{fmt.Sprintf("%d tables captured", len(s.Instances)), "log_reuse_wait_desc is " + s.LogReuseWait}
	if s.RetentionMinutes > 0 {
		notes = append(notes, "the cleanup job keeps changes for "+durationText(minutes(s.RetentionMinutes)))
	}
	return notes
}

func captureJob(s msSnapshot, in Input) Holder {
	held := int64(-1)
	waiting := s.LogReuseWait == "REPLICATION"
	if waiting {
		held = s.LogUsedBytes
	}
	h := Holder{Kind: KindCaptureJob, Name: "Capture job", HeldBytes: held, LimitBytes: max(s.LogSizeBytes, 0),
		UnreadSeconds: -1, LeftSeconds: -1, Hermod: false, Facts: []Fact{{"log_reuse_wait", s.LogReuseWait}}}
	switch {
	case s.JobKnown && !s.JobExists:
		h.State, h.Status, h.Alert = StateStopped, StatusErr, true
		h.Reason = "CDC is enabled but this database has no capture job, so no changes reach any reader" +
			logClause(waiting, held)
		h.Fix = "EXEC sys.sp_cdc_add_job @job_type = N'capture';"
	case s.JobKnown && !s.JobRunning:
		h.State, h.Status, h.Alert = StateStopped, StatusWarn, true
		if waiting {
			h.Status = StatusErr
		}
		h.Reason = "The capture job is not running, so no changes reach any reader" + logClause(waiting, held)
		h.Fix = startCaptureSQL
		h.Caution = "The capture job runs in SQL Server Agent. If the Agent service itself is stopped, start it first; the job starts with it."
	case waiting && held >= in.Thresholds.WarnBytes:
		h.State, h.Status, h.Alert = StateBehind, StatusWarn, true
		h.Reason = fmt.Sprintf("The transaction log waits on replication and holds %s. The capture job is behind, or "+
			"another replication reader is.", bytesText(held))
	case !s.JobKnown && waiting:
		h.State, h.Status = StateBehind, StatusWarn
		h.Reason = "The transaction log waits on replication. Hermod could not read msdb to tell whether the capture job runs."
		h.Fix = startCaptureSQL
	default:
		h.State, h.Status = StateReading, StatusOK
		h.Reason = "The capture job is running and the log is not held for it."
	}
	if s.JobKnown {
		h.Facts = append(h.Facts, Fact{"Capture job", map[bool]string{true: "Running", false: "Not running"}[s.JobRunning]})
	}
	return h
}

func logClause(waiting bool, held int64) string {
	if !waiting {
		return "."
	}
	return fmt.Sprintf(", and SQL Server cannot reuse the transaction log until it runs again (%s used). "+
		"The log file grows until the disk is full.", bytesText(held))
}

func tableOwners(inst msInstance, owners Owners) []Owner {
	full := strings.ToLower(inst.Schema + "." + inst.Table)
	found := owners.Tables[full]
	if inst.Schema == "dbo" || inst.Schema == "" {
		found = append(found, owners.Tables[strings.ToLower(inst.Table)]...)
	}
	return found
}

func captureInstance(inst msInstance, in Input) Holder {
	owners := tableOwners(inst, in.Owners)
	names, _ := flows(owners)
	h := Holder{Kind: KindCaptureInstance, Name: inst.Name, HeldBytes: inst.ChangeTableBytes, UnreadSeconds: -1, LeftSeconds: -1,
		Owners: owners, Hermod: len(owners) > 0,
		Facts: []Fact{{"Table", inst.Schema + "." + inst.Table}}}
	if len(owners) > 0 {
		h.State, h.Status = StateReading, StatusOK
		h.Reason = "Read by " + orFlow(names) + "."
		return h
	}
	// Another program may read it: SQL Server does not say who reads a
	// change table. It costs a write per change either way, so it is worth
	// a look, not an interruption.
	h.State, h.Status = StateOther, StatusWarn
	h.Reason = "No Hermod flow reads this capture instance. If no other program reads it either, " +
		"SQL Server still writes every change of " + inst.Schema + "." + inst.Table + " into it."
	h.Fix = fmt.Sprintf("EXEC sys.sp_cdc_disable_table @source_schema = N%s, @source_name = N%s, @capture_instance = N%s;",
		sqlLiteral(inst.Schema), sqlLiteral(inst.Table), sqlLiteral(inst.Name))
	h.Caution = "Disabling it deletes its change table. Check that no other program reads it first."
	return h
}

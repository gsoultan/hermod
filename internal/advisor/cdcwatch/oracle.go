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
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sijms/go-ora/v2/network"
)

// Oracle warns in its own alert log when a recovery area has less than 15%
// left that it cannot clear by itself, and again below 3%. The same levels
// are used here, so Hermod and a DBA's tools agree.
const (
	areaWarnPercent = 85
	areaErrPercent  = 97
)

// recoveryDest is how V$ARCHIVE_DEST names the recovery area.
const recoveryDest = "USE_DB_RECOVERY_FILE_DEST"

const archiveLogMode = "ARCHIVELOG"

// The views read here, by the name a GRANT takes.
const (
	viewLogMode  = "V_$DATABASE"
	viewArea     = "V_$RECOVERY_FILE_DEST"
	viewDests    = "V_$ARCHIVE_DEST"
	viewArchived = "V_$ARCHIVED_LOG"
)

// Holder names, also what an alert is remembered by.
const (
	areaName       = "Recovery area"
	destNamePrefix = "Archive destination"
)

// oraArea is V$RECOVERY_FILE_DEST: the fast recovery area and its quota.
type oraArea struct {
	Name       string
	LimitBytes int64
	UsedBytes  int64
	// ReclaimableBytes is what Oracle deletes by itself when it needs room.
	ReclaimableBytes int64
	Files            int64
}

func (a oraArea) kept() int64  { return max(a.UsedBytes-a.ReclaimableBytes, 0) }
func (a oraArea) percent() int { return percentOf(a.kept(), a.LimitBytes) }

// oraDest is a local place archived redo is written to.
type oraDest struct {
	ID          int
	Status      string
	Binding     string
	Destination string
	Error       string
}

func (d oraDest) failing() bool {
	switch d.Status {
	case "ERROR", "FULL", "DISABLED", "BAD PARAM":
		return true
	default:
		return false
	}
}

// outOfSpace is whether d fails for want of room in the recovery area:
// ORA-19809 is its quota reached, ORA-19804 a file that does not fit in it.
func (d oraDest) outOfSpace() bool {
	return d.Status == "FULL" || strings.Contains(d.Error, "ORA-19809") || strings.Contains(d.Error, "ORA-19804")
}

// oraArchived is the archived redo still on disk, and what was written in
// the last 24 hours.
type oraArchived struct {
	Bytes        int64
	Files        int64
	LastDayBytes int64
}

// oraSnapshot is what was read from an Oracle database.
type oraSnapshot struct {
	// Stuck is set when the database refused the login with ORA-00257:
	// nothing else could be read then.
	Stuck bool
	// LogMode is V$DATABASE.LOG_MODE; empty when not readable.
	LogMode string
	// Area is nil when the database has no recovery area.
	Area  *oraArea
	Dests []oraDest
	// ArchivedBytes is the archived redo still on disk, LastDayBytes what
	// was written in the last 24 hours; both -1 when not readable.
	ArchivedBytes int64
	ArchivedFiles int64
	LastDayBytes  int64
	// ByDest splits that by the destination that wrote it.
	ByDest map[int]oraArchived
	// Hidden names the views the user may not read.
	Hidden []string

	// How far back the redo logs reach. CurrentSCN is 0 when that was not
	// read, and ReachHidden says it is for want of a grant.
	OldestSCN, CurrentSCN uint64
	OldestAt, CurrentAt   time.Time
	ReachHidden           bool
	// Times is when the change at each saved SCN was made, for those Oracle
	// still knows.
	Times map[uint64]time.Time
}

// archivedAt is what destination id wrote. With a single destination that is
// everything, also files Oracle no longer knows the writer of.
func (s oraSnapshot) archivedAt(id int) oraArchived {
	if len(s.Dests) == 1 || s.ArchivedBytes < 0 {
		return oraArchived{Bytes: s.ArchivedBytes, Files: s.ArchivedFiles, LastDayBytes: s.LastDayBytes}
	}
	return s.ByDest[id]
}

const oraAreaSQL = `SELECT NAME, SPACE_LIMIT, SPACE_USED, SPACE_RECLAIMABLE, NUMBER_OF_FILES
FROM V$RECOVERY_FILE_DEST WHERE NAME IS NOT NULL AND SPACE_LIMIT > 0`

// On a primary database a local destination is PRIMARY, on a standby LOCAL.
const oraDestsSQL = `SELECT DEST_ID, STATUS, BINDING, DESTINATION, ERROR
FROM V$ARCHIVE_DEST WHERE STATUS <> 'INACTIVE' AND TARGET IN ('PRIMARY', 'LOCAL') ORDER BY DEST_ID`

// With a recovery area only the files in it count towards its quota.
const oraArchivedSQL = `SELECT DEST_ID,
	NVL(SUM(CASE WHEN DELETED = 'NO' AND NAME IS NOT NULL THEN BLOCKS * BLOCK_SIZE END), 0),
	COUNT(CASE WHEN DELETED = 'NO' AND NAME IS NOT NULL THEN 1 END),
	NVL(SUM(CASE WHEN COMPLETION_TIME > SYSDATE - 1 THEN BLOCKS * BLOCK_SIZE END), 0)
FROM V$ARCHIVED_LOG WHERE STANDBY_DEST = 'NO' AND (:1 = 0 OR IS_RECOVERY_DEST_FILE = 'YES')
GROUP BY DEST_ID`

func readOracle(ctx context.Context, db *sql.DB, places []SourcePlace) (oraSnapshot, error) {
	s := oraSnapshot{ArchivedBytes: -1, LastDayBytes: -1}
	if err := db.PingContext(ctx); archiverStuck(err) {
		s.Stuck = true
		return s, nil
	} else if err != nil {
		return s, fmt.Errorf("could not reach the database: %w", err)
	}
	// Each view needs a grant of its own, so one that is refused hides only
	// its own part of the report.
	for _, part := range []struct {
		view string
		read func(context.Context, *sql.DB) error
	}{
		{viewLogMode, s.readLogMode},
		{viewArea, s.readArea},
		{viewDests, s.readDests},
		{viewArchived, s.readArchived},
	} {
		if err := part.read(ctx, db); err != nil {
			if !notGranted(err) {
				return s, fmt.Errorf("read %s: %w", part.view, err)
			}
			s.Hidden = append(s.Hidden, part.view)
		}
	}
	if err := s.readReach(ctx, db, places); err != nil {
		return s, err
	}
	return s, nil
}

// notGranted is whether err is Oracle's answer for a view the user has no
// right to: ORA-00942, as if it did not exist, or ORA-01031.
func notGranted(err error) bool {
	ora, ok := errors.AsType[*network.OracleError](err)
	return ok && (ora.ErrCode == 942 || ora.ErrCode == 1031)
}

// archiverStuck is whether err is ORA-00257. Once archived redo cannot be
// written, Oracle lets nobody but SYSDBA log in.
func archiverStuck(err error) bool {
	ora, ok := errors.AsType[*network.OracleError](err)
	return ok && ora.ErrCode == 257
}

func (s *oraSnapshot) readLogMode(ctx context.Context, db *sql.DB) error {
	return db.QueryRowContext(ctx, "SELECT LOG_MODE FROM V$DATABASE").Scan(&s.LogMode)
}

func (s *oraSnapshot) readArea(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, oraAreaSQL)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var a oraArea
		if err := rows.Scan(&a.Name, &a.LimitBytes, &a.UsedBytes, &a.ReclaimableBytes, &a.Files); err != nil {
			return err
		}
		s.Area = &a
	}
	return rows.Err()
}

func (s *oraSnapshot) readDests(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, oraDestsSQL)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var d oraDest
		// Oracle stores an empty string as NULL.
		var dest, failure sql.NullString
		if err := rows.Scan(&d.ID, &d.Status, &d.Binding, &dest, &failure); err != nil {
			return err
		}
		d.Destination, d.Error = dest.String, strings.TrimSpace(failure.String)
		s.Dests = append(s.Dests, d)
	}
	return rows.Err()
}

func (s *oraSnapshot) readArchived(ctx context.Context, db *sql.DB) error {
	onlyArea := 0
	if s.Area != nil {
		onlyArea = 1
	}
	rows, err := db.QueryContext(ctx, oraArchivedSQL, onlyArea)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	var total oraArchived
	byDest := map[int]oraArchived{}
	for rows.Next() {
		var id int
		var a oraArchived
		if err := rows.Scan(&id, &a.Bytes, &a.Files, &a.LastDayBytes); err != nil {
			return err
		}
		byDest[id] = a
		total.Bytes += a.Bytes
		total.Files += a.Files
		total.LastDayBytes += a.LastDayBytes
	}
	if err := rows.Err(); err != nil {
		return err
	}
	s.ArchivedBytes, s.ArchivedFiles, s.LastDayBytes, s.ByDest = total.Bytes, total.Files, total.LastDayBytes, byDest
	return nil
}

func assessOracle(s oraSnapshot, in Input) Report {
	in = in.normalized()
	r := Report{Engine: EngineOracle, Limited: s.limited(), Unseen: s.unseen(in)}
	switch {
	case s.Stuck:
		r.Holders = append(r.Holders, archiverStopped(in))
	case s.LogMode != "" && s.LogMode != archiveLogMode:
		r.Holders = append(r.Holders, archivingOff(in))
	default:
		r.Holders = append(r.Holders, archiveHolders(s, in)...)
		if s.LogMode != "" {
			r.Notes = []string{"archive logging is on"}
		}
	}
	if redo := redoHolders(s, in); len(redo) > 0 {
		r.Holders = append(r.Holders, redo...)
		r.Notes = append(r.Notes, "Oracle does not say when a backup job will delete archived redo, so Hermod warns by how much of what is kept a flow is behind")
	}
	r.finish()
	return r
}

// limited says which grants would show the rest.
func (s oraSnapshot) limited() string {
	var out []string
	if len(s.Hidden) > 0 {
		out = append(out, "Hermod could not read all of the archive log space. Grant the user SELECT on "+strings.Join(s.Hidden, ", ")+".")
	}
	if s.ReachHidden {
		out = append(out, redoHidden)
	}
	return strings.Join(out, " ")
}

// unseen is what this snapshot cannot say is fine.
func (s oraSnapshot) unseen(in Input) []string {
	if s.Stuck {
		return []string{""}
	}
	var out []string
	if slices.Contains(s.Hidden, viewArea) {
		out = append(out, areaName)
	}
	if slices.Contains(s.Hidden, viewDests) {
		out = append(out, destNamePrefix)
	}
	if s.ReachHidden {
		for _, p := range in.Owners.Places {
			out = append(out, p.Name)
		}
	}
	return out
}

func archiveHolders(s oraSnapshot, in Input) []Holder {
	var out []Holder
	if s.Area != nil {
		out = append(out, recoveryArea(s, in))
	}
	for _, d := range s.Dests {
		switch {
		case d.Destination == recoveryDest && s.Area != nil:
			// Already reported as the recovery area.
		case d.failing():
			out = append(out, failingDest(d, s.stops(d), in))
		case d.Destination == recoveryDest:
			// It works, but how full it is is hidden; Limited says so.
		case s.Area == nil && d.Status == "VALID":
			out = append(out, plainDest(d, s, in))
		}
	}
	return out
}

// stops is whether the database stops when d cannot be written: it is
// mandatory, or no other local destination works.
func (s oraSnapshot) stops(d oraDest) bool {
	if d.Binding == "MANDATORY" {
		return true
	}
	for _, other := range s.Dests {
		if other.ID != d.ID && other.Status == "VALID" {
			return false
		}
	}
	return true
}

func archiveHolder(name string, in Input) Holder {
	return Holder{Kind: KindArchiveArea, Name: name, State: StateReading, Status: StatusOK,
		HeldBytes: -1, UnreadSeconds: -1, LeftSeconds: -1, Owners: in.Owners.LogMiner}
}

const (
	whenFull   = " When it is full, Oracle cannot archive redo and every change on the database waits (ORA-00257), for every program, not only Hermod."
	onceFailed = " Once the online redo logs are used up, every change on the database waits (ORA-00257), for every program, not only Hermod."
	otherWorks = " Another destination still works, so the database goes on, with one copy fewer."
)

// areaDest is the destination that archives to the recovery area; ok is
// false when none is known.
func (s oraSnapshot) areaDest() (d oraDest, ok bool) {
	for _, d := range s.Dests {
		if d.Destination == recoveryDest {
			return d, true
		}
	}
	return oraDest{}, false
}

func recoveryArea(s oraSnapshot, in Input) Holder {
	a := *s.Area
	h := archiveHolder(areaName, in)
	h.HeldBytes, h.LimitBytes = a.kept(), a.LimitBytes
	h.Facts = []Fact{{"Place", a.Name}, {"Oracle can clear", bytesText(a.ReclaimableBytes)}}
	if s.ArchivedBytes >= 0 {
		h.Facts = append(h.Facts, Fact{"Archived redo", bytesText(s.ArchivedBytes)}, Fact{"Written in the last day", bytesText(s.LastDayBytes)})
	}
	h.Reason = fmt.Sprintf("The recovery area is %d%% full: %s of %s, not counting what Oracle can clear by itself.",
		a.percent(), bytesText(a.kept()), bytesText(a.LimitBytes))
	dest, known := s.areaDest()
	failing := known && dest.failing()
	switch {
	case failing:
		h.State, h.Status = StateFull, StatusErr
		h.Reason = "Oracle cannot archive redo to the recovery area" + errorClause(dest) + " " + h.Reason
	case a.percent() >= areaErrPercent:
		h.State, h.Status = StateFilling, StatusErr
	case a.percent() >= areaWarnPercent:
		h.State, h.Status = StateFilling, StatusWarn
	default:
		return h
	}
	if failing && a.percent() < areaWarnPercent && !dest.outOfSpace() {
		h.Caution = brokenCaution(in)
	} else {
		h.Fix = fmt.Sprintf("ALTER SYSTEM SET db_recovery_file_dest_size = %dG SCOPE = BOTH;", largerAreaGB(a.LimitBytes))
		h.Caution = "Check that the disk has that room, and run it in CDB$ROOT on a multitenant database. " + freeingCaution(in)
	}
	switch {
	case known && !s.stops(dest):
		h.Status = StatusWarn
		h.Reason += otherWorks
		return h
	case failing:
		h.Reason += onceFailed
	default:
		h.Reason += whenFull
		if d, ok := timeToFill(a.LimitBytes-a.kept(), s.LastDayBytes); ok {
			h.Reason += fmt.Sprintf(" At the last day's pace that takes about %s if nothing is deleted.", durationText(d))
		}
	}
	h.Alert = true
	return h
}

// brokenCaution is for a destination that fails for another reason than a
// full recovery area.
func brokenCaution(in Input) string {
	return "Make room on that disk or correct the destination; Oracle tries it again by itself. " + freeingCaution(in)
}

// freeingCaution is the other way out, and what it costs a LogMiner flow.
func freeingCaution(in Input) string {
	reader := "the LogMiner flow"
	if names, _ := flows(in.Owners.LogMiner); len(names) > 0 {
		reader = joinNames(names)
	}
	return "To free space instead, back up archived redo with RMAN to a disk outside the recovery area, deleting the originals (BACKUP FORMAT '/another/disk/%U' ARCHIVELOG ALL DELETE INPUT). " +
		"Make sure " + reader + " has caught up first: redo deleted before Hermod reads it is lost to the flow."
}

func errorClause(d oraDest) string {
	if d.Error == "" {
		return " (status " + d.Status + ")."
	}
	return ": " + strings.TrimSuffix(d.Error, ".") + "."
}

func failingDest(d oraDest, stops bool, in Input) Holder {
	h := archiveHolder(fmt.Sprintf("%s %d", destNamePrefix, d.ID), in)
	h.Facts = []Fact{{"Place", d.Destination}, {"Status", d.Status}, {"Binding", d.Binding}}
	h.Reason = "Oracle cannot write archived redo here" + errorClause(d)
	if !stops {
		h.State, h.Status = StateFull, StatusWarn
		h.Reason += otherWorks
		return h
	}
	h.State, h.Status, h.Alert = StateFull, StatusErr, true
	h.Reason += onceFailed
	h.Caution = brokenCaution(in)
	return h
}

func plainDest(d oraDest, s oraSnapshot, in Input) Holder {
	h := archiveHolder(fmt.Sprintf("%s %d", destNamePrefix, d.ID), in)
	archived := s.archivedAt(d.ID)
	h.HeldBytes = archived.Bytes
	h.Facts = []Fact{{"Place", d.Destination}}
	if archived.Bytes >= 0 {
		h.Facts = append(h.Facts, Fact{"Files", strconv.FormatInt(archived.Files, 10)}, Fact{"Written in the last day", bytesText(archived.LastDayBytes)})
	}
	h.Reason = "Oracle writes archived redo here without trouble. It is an ordinary directory, and Oracle does not report how full its disk is, " +
		"so Hermod can only warn once writing fails. Watch the free space on the database server."
	return h
}

func archiverStopped(in Input) Holder {
	h := archiveHolder("Archive area", in)
	h.State, h.Status, h.Alert = StateFull, StatusErr, true
	h.Reason = "Oracle refuses every login except SYSDBA's because it cannot archive redo (ORA-00257), almost always because the place it archives to is full. " +
		"Changes on the database wait until there is room, for every program, not only Hermod."
	h.Caution = "Log in as SYSDBA: V$RECOVERY_FILE_DEST and V$ARCHIVE_DEST show where archived redo goes and how full it is. " +
		"If the recovery area is full and its disk has room, raise db_recovery_file_dest_size. " + freeingCaution(in)
	return h
}

func archivingOff(in Input) Holder {
	h := archiveHolder("Archive logging", in)
	h.State, h.Status = StateOff, StatusWarn
	h.Reason = "Archive logging is off, so Oracle overwrites redo as soon as the online logs come round again. " +
		"A LogMiner flow that stops or falls behind for longer than that loses changes."
	h.Fix = "SHUTDOWN IMMEDIATE\nSTARTUP MOUNT\nALTER DATABASE ARCHIVELOG;\nALTER DATABASE OPEN;"
	h.Caution = "This restarts the database. Give the archived redo a place with room, and a job that deletes old files, or it fills the disk."
	return h
}

// percentOf rounds down, so 100% is only said of something full.
func percentOf(n, limit int64) int {
	if limit <= 0 {
		return 0
	}
	return int(float64(n) / float64(limit) * 100)
}

// largerAreaGB is half as much again, in whole gigabytes.
func largerAreaGB(limit int64) int64 {
	const gb = int64(1) << 30
	return (limit + limit/2 + gb - 1) / gb
}

// timeToFill is how long left bytes last at perDay. Beyond a month it says
// nothing: a day's pace does not predict that far.
func timeToFill(left, perDay int64) (time.Duration, bool) {
	if left <= 0 || perDay <= 0 {
		return 0, false
	}
	days := float64(left) / float64(perDay)
	if days > 30 {
		return 0, false
	}
	return time.Duration(days * float64(24*time.Hour)), true
}

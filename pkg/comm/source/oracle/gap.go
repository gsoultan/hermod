// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package oracle

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gsoultan/hermod"
)

// lmLogRange is one redo log that can still be read: it holds the changes
// from first up to, not including, next.
type lmLogRange struct {
	thread, seq uint64
	first, next uint64
}

// oldestMinable is the lowest SCN from which every later change is still in
// the redo logs. A log deleted in the middle counts: LogMiner cannot mine
// across it, so older logs before it are of no use. In RAC every instance
// writes its own thread, and all of them have to reach back that far.
func oldestMinable(logs []lmLogRange) (uint64, bool) {
	byThread := map[uint64][]lmLogRange{}
	for _, l := range logs {
		byThread[l.thread] = append(byThread[l.thread], l)
	}
	var oldest uint64
	for _, run := range byThread {
		slices.SortFunc(run, func(a, b lmLogRange) int { return cmp.Compare(b.seq, a.seq) })
		first := run[0]
		for _, l := range run[1:] {
			if l.seq != first.seq && l.seq != first.seq-1 {
				break
			}
			first = l
		}
		oldest = max(oldest, first.first)
	}
	return oldest, len(byThread) > 0
}

// Redo logs of the database's current incarnation that are still on disk. An
// online log not yet overwritten and its archived copy are both listed.
const (
	queryArchivedRanges = `SELECT TO_CHAR(THREAD#), TO_CHAR(SEQUENCE#), TO_CHAR(FIRST_CHANGE#), TO_CHAR(NEXT_CHANGE#)
	FROM V$ARCHIVED_LOG
	WHERE NAME IS NOT NULL AND DELETED = 'NO' AND STATUS = 'A'
	AND RESETLOGS_CHANGE# = (SELECT RESETLOGS_CHANGE# FROM V$DATABASE)`
	queryOnlineRanges = `SELECT TO_CHAR(THREAD#), TO_CHAR(SEQUENCE#), TO_CHAR(FIRST_CHANGE#), TO_CHAR(NEXT_CHANGE#)
	FROM V$LOG WHERE STATUS IN ('CURRENT', 'ACTIVE', 'INACTIVE')`
)

// querier is a session or a pool of them.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// insidePDB reports whether the session is in a pluggable database. A server
// too old to have them does not know the question.
func insidePDB(ctx context.Context, q querier) bool {
	var id string
	err := q.QueryRowContext(ctx, "SELECT NVL(SYS_CONTEXT('USERENV', 'CON_ID'), '0') FROM DUAL").Scan(&id)
	n, convErr := strconv.Atoi(id)
	return err == nil && convErr == nil && n > 2 // 1 is CDB$ROOT, 2 PDB$SEED
}

func readableLogs(ctx context.Context, q querier) ([]lmLogRange, error) {
	online := queryOnlineRanges
	if insidePDB(ctx, q) {
		// There LogMiner picks the files itself, and once a log is archived it
		// wants the archived copy: with that deleted it reports a missing log
		// though the online one is still whole.
		online += " AND ARCHIVED = 'NO'"
	}
	rows, err := q.QueryContext(ctx, queryArchivedRanges+" UNION ALL "+online)
	if err != nil {
		return nil, fmt.Errorf("oracle logminer: list redo logs (grant SELECT ON V_$ARCHIVED_LOG and V_$LOG): %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []lmLogRange
	for rows.Next() {
		var text [4]string
		if err := rows.Scan(&text[0], &text[1], &text[2], &text[3]); err != nil {
			return nil, fmt.Errorf("oracle logminer: list redo logs: %w", err)
		}
		var n [4]uint64
		for i, s := range text {
			if n[i], err = strconv.ParseUint(s, 10, 64); err != nil {
				return nil, fmt.Errorf("oracle logminer: list redo logs: %w", err)
			}
		}
		out = append(out, lmLogRange{thread: n[0], seq: n[1], first: n[2], next: n[3]})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("oracle logminer: list redo logs: %w", err)
	}
	return out, nil
}

// checkGap says whether the redo from start on is gone, given that LogMiner
// reported a missing log. It returns nil when the logs do reach back to
// start, so the caller's own error stands. When a person has accepted this
// gap it moves the reader past it and returns skipped.
func (lm *logMiner) checkGap(ctx context.Context, start uint64) (skipped bool, err error) {
	logs, err := readableLogs(ctx, lm.conn)
	if err != nil {
		return false, err
	}
	oldest, ok := oldestMinable(logs)
	if !ok || start >= oldest {
		return false, nil
	}
	if lm.acceptedGapAt(start) {
		lm.skipTo(oldest)
		lm.src.log("WARN", "Continuing past missing changes, as a person accepted the gap",
			"last_read_scn", start, "continuing_from_scn", oldest)
		return true, nil
	}
	lastRead := strconv.FormatUint(start, 10)
	return false, &hermod.ChangesMissing{
		Engine:       "oracle",
		LastRead:     lastRead,
		OldestKept:   strconv.FormatUint(oldest, 10),
		LastReadAt:   scnTime(ctx, lm.conn, start),
		OldestKeptAt: scnTime(ctx, lm.conn, oldest),
		Cause:        "the archived redo logs that held them were deleted before Hermod read them",
		// More redo goes while a person decides, so the gap is known by where
		// reading stopped.
		Accept: lastRead,
	}
}

// scnTime is when the change at scn was made; zero when Oracle no longer
// knows, as it keeps the mapping for a few days only. The answer is in the
// server's own time zone, which the query takes off.
func scnTime(ctx context.Context, q querier, scn uint64) time.Time {
	var s string
	if err := q.QueryRowContext(ctx,
		`SELECT TO_CHAR(SYS_EXTRACT_UTC(FROM_TZ(SCN_TO_TIMESTAMP(:1), TO_CHAR(SYSTIMESTAMP, 'TZH:TZM'))), 'YYYY-MM-DD"T"HH24:MI:SS') FROM DUAL`,
		int64(scn)).Scan(&s); err != nil {
		return time.Time{}
	}
	t, err := time.Parse("2006-01-02T15:04:05", s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// skipTo moves the reader and the position it saves past redo that is gone.
func (lm *logMiner) skipTo(scn uint64) {
	lm.mu.Lock()
	defer lm.mu.Unlock()
	lm.proc.boundary = scn
	lm.acked.Low = scn
}

func (lm *logMiner) acceptedGapAt(scn uint64) bool {
	lm.mu.Lock()
	defer lm.mu.Unlock()
	return lm.acceptedGap != "" && lm.acceptedGap == strconv.FormatUint(scn, 10)
}

// SetAcceptedGap records the SCN (as the gap reported it) a person agreed to
// continue past after redo was deleted. A later gap, after a newer SCN, is
// reported again. It applies to LogMiner only, so call it after SetLogMiner;
// a source that polls cannot lose its place.
func (o *OracleSource) SetAcceptedGap(scn string) {
	o.mu.Lock()
	lm := o.lm
	o.mu.Unlock()
	if lm == nil {
		return
	}
	lm.mu.Lock()
	lm.acceptedGap = strings.TrimSpace(scn)
	lm.mu.Unlock()
}

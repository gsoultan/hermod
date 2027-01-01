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
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gsoultan/hermod/pkg/comm/source/mysql"
)

// myReader is a connection streaming the binlog: a replica or a CDC tool.
type myReader struct {
	ID      int64
	User    string
	Host    string
	Seconds int64
	Command string
}

// mySnapshot is what was read from a MySQL or MariaDB server.
type mySnapshot struct {
	LogBin bool
	// ExpireSeconds is how long binlog is kept: 0 for never deleted.
	ExpireSeconds int64
	// BinlogBytes adds up SHOW BINARY LOGS; -1 when not readable.
	BinlogBytes int64
	BinlogFiles int
	Readers     []myReader
	// Files are the binlog files kept, oldest first; the last is the one
	// being written.
	Files []string
	// Finished is when the server finished writing a file, for the files a
	// flow's place is in. Its deletion is counted from then.
	Finished map[string]time.Time
	// Server is the server's identity, as a source's state names it.
	Server  string
	Limited string
}

const myVariablesSQL = `SHOW VARIABLES WHERE Variable_name IN ('log_bin', 'binlog_expire_logs_seconds', 'expire_logs_days')`

const myReadersSQL = `SELECT ID, USER, HOST, TIME, COMMAND FROM information_schema.PROCESSLIST WHERE COMMAND LIKE 'Binlog Dump%'`

func readMySQL(ctx context.Context, db *sql.DB) (mySnapshot, error) {
	s := mySnapshot{BinlogBytes: -1}
	vars, err := myVariables(ctx, db)
	if err != nil {
		return s, fmt.Errorf("could not reach the database: %w", err)
	}
	s.LogBin = strings.EqualFold(vars["log_bin"], "ON") || vars["log_bin"] == "1"
	s.ExpireSeconds = expireSeconds(vars)
	if !s.LogBin {
		return s, nil
	}
	var limited []string
	if s.BinlogBytes, s.Files, err = binlogFiles(ctx, db); err != nil {
		s.BinlogBytes = -1
		limited = append(limited, "the binlog size (grant REPLICATION CLIENT)")
	}
	s.BinlogFiles = len(s.Files)
	if s.Readers, err = binlogReaders(ctx, db); err != nil {
		limited = append(limited, "who reads the binlog (grant PROCESS)")
	}
	if len(limited) > 0 {
		s.Limited = "Hermod could not see " + strings.Join(limited, " or ") + "."
	}
	return s, nil
}

func myVariables(ctx context.Context, db *sql.DB) (map[string]string, error) {
	rows, err := db.QueryContext(ctx, myVariablesSQL)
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

// expireSeconds reads retention the way the server does: MySQL 8 and
// MariaDB 10.6 use binlog_expire_logs_seconds, older servers
// expire_logs_days; both zero means binlog is never deleted.
func expireSeconds(vars map[string]string) int64 {
	if s, err := strconv.ParseInt(vars["binlog_expire_logs_seconds"], 10, 64); err == nil && s > 0 {
		return s
	}
	if d, err := strconv.ParseFloat(vars["expire_logs_days"], 64); err == nil && d > 0 {
		return int64(d * 86400)
	}
	return 0
}

// binlogFiles lists SHOW BINARY LOGS and adds up the sizes. Its columns
// differ between versions (MySQL 8 adds Encrypted), so File_size is found by
// name; the file's own name is always first.
func binlogFiles(ctx context.Context, db *sql.DB) (int64, []string, error) {
	rows, err := db.QueryContext(ctx, "SHOW BINARY LOGS")
	if err != nil {
		return -1, nil, err
	}
	defer func() { _ = rows.Close() }()
	cols, err := rows.Columns()
	if err != nil {
		return -1, nil, err
	}
	sizeAt := -1
	for i, c := range cols {
		if strings.EqualFold(c, "File_size") {
			sizeAt = i
		}
	}
	var total int64
	var files []string
	for rows.Next() {
		vals := make([]sql.RawBytes, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return -1, nil, err
		}
		files = append(files, string(vals[0]))
		if sizeAt >= 0 {
			n, _ := strconv.ParseInt(string(vals[sizeAt]), 10, 64)
			total += n
		}
	}
	return total, files, rows.Err()
}

func binlogReaders(ctx context.Context, db *sql.DB) ([]myReader, error) {
	rows, err := db.QueryContext(ctx, myReadersSQL)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []myReader
	for rows.Next() {
		var r myReader
		var host sql.NullString
		if err := rows.Scan(&r.ID, &r.User, &host, &r.Seconds, &r.Command); err != nil {
			return nil, err
		}
		r.Host = host.String
		out = append(out, r)
	}
	return out, rows.Err()
}

func assessMySQL(s mySnapshot, in Input) Report {
	in = in.normalized()
	r := Report{Engine: EngineMySQL, Limited: s.Limited}
	if !s.LogBin {
		r.Notes = []string{"binary logging is off, so nothing here keeps a change log for a reader"}
		r.finish()
		return r
	}
	r.Holders = append(r.Holders, binlogRetention(s, in))
	for _, p := range in.Owners.Places {
		if st, ok := binlogStanding(s, p, in.Now); ok {
			r.Holders = append(r.Holders, placeHolder(p, st))
		}
	}
	for _, rd := range s.Readers {
		r.Holders = append(r.Holders, binlogReader(rd, in))
	}
	r.Notes = []string{
		fmt.Sprintf("%d binlog readers connected", len(s.Readers)),
		"MySQL deletes binlog by age, not per reader, so a reader that stops does not keep it; one that stops for longer than the retention loses its place",
	}
	r.finish()
	return r
}

func binlogRetention(s mySnapshot, in Input) Holder {
	h := Holder{Kind: KindBinlogRetention, Name: "Binlog retention", HeldBytes: s.BinlogBytes, UnreadSeconds: -1, LeftSeconds: -1,
		Facts: []Fact{{"Files", strconv.Itoa(s.BinlogFiles)}}}
	if s.ExpireSeconds > 0 {
		keep := time.Duration(s.ExpireSeconds) * time.Second
		h.State, h.Status = StateReading, StatusOK
		h.Reason = "Binlog is kept for " + durationText(keep) + " and then deleted. A Hermod flow stopped for longer than that loses its place."
		h.Facts = append(h.Facts, Fact{"Kept for", durationText(keep)})
		return h
	}
	h.State, h.Status = StateOther, StatusWarn
	h.Reason = "Binlog is never deleted (binlog_expire_logs_seconds and expire_logs_days are both 0), so it grows until the disk is full, unless something outside MySQL purges it."
	h.Alert = s.BinlogBytes >= in.Thresholds.WarnBytes
	h.Fix = "SET PERSIST binlog_expire_logs_seconds = 604800; -- 7 days"
	h.Caution = "Keep it longer than the longest time a Hermod flow or a replica may be stopped, or that reader loses its place. On MariaDB, SET GLOBAL and add it to my.cnf."
	return h
}

func binlogReader(rd myReader, in Input) Holder {
	owners := in.Owners.Users[strings.ToLower(rd.User)]
	host, _, _ := strings.Cut(rd.Host, ":")
	h := Holder{Kind: KindBinlogReader, Name: "Binlog reader " + host, Client: rd.User,
		HeldBytes: -1, UnreadSeconds: -1, LeftSeconds: -1, Owners: owners, Hermod: len(owners) > 0, State: StateOther, Status: StatusOK,
		Facts: []Fact{{"User", rd.User}, {"Connected for", durationText(time.Duration(rd.Seconds) * time.Second)}, {"Command", rd.Command}}}
	if h.Hermod {
		names, _ := flows(owners)
		h.State = StateReading
		h.Reason = "Hermod, for " + orFlow(names) + "."
		return h
	}
	h.Reason = fmt.Sprintf("A replica or another change capture tool, connected as %q. It does not make MySQL keep binlog, but it reads every change.", rd.User)
	return h
}

const (
	binlogKeepFix     = "SET PERSIST binlog_expire_logs_seconds = 1209600; -- 14 days"
	binlogKeepCaution = "The binlog takes more disk the longer it is kept. On MariaDB, SET GLOBAL and add it to my.cnf."
)

// readPlaces reads what placing each flow's position takes: the server's
// identity, and when it finished the files those positions are in. created
// is asked only about a file the server has moved on from, which a flow that
// keeps up is not in.
func (s *mySnapshot) readPlaces(ctx context.Context, db *sql.DB, places []SourcePlace, created func(ctx context.Context, file string) (time.Time, error)) error {
	if len(places) == 0 || len(s.Files) == 0 {
		return nil
	}
	// Unknown is fine: a place is then judged as if it were on this server.
	s.Server, _ = mysql.ServerIdentity(ctx, db)
	if s.ExpireSeconds == 0 || created == nil {
		return nil
	}
	s.Finished = map[string]time.Time{}
	for _, p := range places {
		file, _, _ := mysql.SavedPlace(p.State)
		i := slices.Index(s.Files, file)
		if _, known := s.Finished[file]; known || i < 0 || i == len(s.Files)-1 {
			continue
		}
		at, err := created(ctx, s.Files[i+1])
		if err != nil {
			// Not passed over: the flow would look safe, and a warning already
			// sent would be taken back.
			return fmt.Errorf("could not read when MySQL finished %s: %w", file, err)
		}
		s.Finished[file] = at
	}
	return nil
}

// binlogStanding compares a flow's place with the files kept; false when
// there is nothing to compare.
func binlogStanding(s mySnapshot, p SourcePlace, now time.Time) (standing, bool) {
	file, server, ok := mysql.SavedPlace(p.State)
	if !ok || len(s.Files) == 0 || (server != "" && s.Server != "" && server != s.Server) {
		return standing{}, false
	}
	st := standing{fix: binlogKeepFix, caution: binlogKeepCaution, facts: []Fact{{"Reads on in", file}}}
	if mysql.BinlogOlder(file, s.Files[0]) {
		st.lost = true
		st.where = "The next changes to read were in " + file + ", which MySQL has deleted; the oldest it still has is " + s.Files[0] + "."
		return st, true
	}
	finished, known := s.Finished[file]
	if !known || s.ExpireSeconds == 0 {
		return st, true
	}
	keep := time.Duration(s.ExpireSeconds) * time.Second
	st.behind = now.Sub(finished)
	st.used = float64(st.behind) / float64(keep)
	st.left, st.leftKnown = keep-st.behind, true
	st.where = "The next changes to read are in " + file + ", which MySQL finished writing " + durationText(st.behind) + " ago. It keeps a finished file for " +
		durationText(keep) + ", so it can delete this one " + whenText(st.left) + "."
	return st, true
}

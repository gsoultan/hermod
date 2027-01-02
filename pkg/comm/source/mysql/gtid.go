// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/go-mysql-org/go-mysql/mysql"
	"github.com/google/uuid"
	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/infra/mysqldriver"
)

// Resuming by GTID.
//
// A binlog file and offset mean something on one server only. A GTID names a
// transaction on every server that has it, so the set of GTIDs read so far
// says where to go on from after a failover, whichever replica took over.
//
// Both are kept. The set is used whenever it is known and the server has
// gtid_mode = ON; the file and offset otherwise, and there a failover still
// stops the source (failover.go).

// gtidSetKey is where the state holds the GTIDs read and acknowledged.
const gtidSetKey = "gtid_set"

// gtid is one transaction's identifier; the zero value is none.
type gtid struct {
	sid uuid.UUID
	gno int64
}

// gtidServer is what the server answering now says of its own history.
type gtidServer struct {
	uuid string
	// executed is every transaction it has committed, owned the ones being
	// committed now, and purged those no longer in its binlogs.
	executed, owned, purged *mysql.MysqlGTIDSet
}

// readGTIDServer reads the server's GTID sets, or returns nil when it cannot
// be followed by GTID: gtid_mode is not ON, the server is MariaDB, or its
// sets hold tagged GTIDs (MySQL 8.3), which the binlog reader cannot follow.
func readGTIDServer(ctx context.Context, db *sql.DB, serverUUID string) (*gtidServer, error) {
	mode, err := gtidMode(ctx, db)
	if err != nil {
		return nil, err
	}
	var owned, executed, purged string
	if !strings.EqualFold(mode, "ON") {
		return nil, nil
	}
	// Owned before executed: a transaction moves from the first to the
	// second, so in this order none is missed in both.
	if err := db.QueryRowContext(ctx, "SELECT @@GLOBAL.gtid_owned").Scan(&owned); err != nil {
		return nil, err
	}
	if err := db.QueryRowContext(ctx, "SELECT @@GLOBAL.gtid_executed").Scan(&executed); err != nil {
		return nil, err
	}
	if err := db.QueryRowContext(ctx, "SELECT @@GLOBAL.gtid_purged").Scan(&purged); err != nil {
		return nil, err
	}
	srv := gtidServer{uuid: strings.ToLower(serverUUID)}
	if !srv.parse(owned, executed, purged) {
		return nil, nil
	}
	return &srv, nil
}

// parse fills in the sets, and reports whether all of them could be read.
func (s *gtidServer) parse(owned, executed, purged string) bool {
	var errOwned, errExecuted, errPurged error
	s.owned, errOwned = parseOwnedGTIDs(owned)
	s.executed, errExecuted = parseGTIDs(executed)
	s.purged, errPurged = parseGTIDs(purged)
	return errors.Join(errOwned, errExecuted, errPurged) == nil
}

// gtidMode is the server's gtid_mode, or "" on MariaDB, which has none.
func gtidMode(ctx context.Context, db *sql.DB) (string, error) {
	var mode string
	err := db.QueryRowContext(ctx, "SELECT @@GLOBAL.gtid_mode").Scan(&mode)
	if code, ok := mysqldriver.ErrorCode(err); ok && code == erUnknownSystemVariable {
		return "", nil
	}
	return mode, err
}

func parseGTIDs(s string) (*mysql.MysqlGTIDSet, error) {
	set, err := mysql.ParseMysqlGTIDSet(strings.TrimSpace(s))
	if err != nil {
		return nil, err
	}
	parsed, ok := set.(*mysql.MysqlGTIDSet)
	if !ok {
		return nil, fmt.Errorf("unexpected GTID set type %T", set)
	}
	return parsed, nil
}

// parseOwnedGTIDs reads @@gtid_owned, "uuid:number#thread:number#thread,...".
func parseOwnedGTIDs(s string) (*mysql.MysqlGTIDSet, error) {
	parts := strings.Split(s, ":")
	for i, part := range parts {
		number, rest, found := strings.Cut(part, "#")
		if !found {
			continue
		}
		// The last number of one server is followed by the next server's uuid.
		if _, next, more := strings.Cut(rest, ","); more {
			number += "," + next
		}
		parts[i] = number
	}
	return parseGTIDs(strings.Join(parts, ":"))
}

// plus and minus return new sets; the library's own change their receiver,
// and its Add shares the other set's intervals with it.
func plus(a, b *mysql.MysqlGTIDSet) *mysql.MysqlGTIDSet {
	out := cloneGTIDs(a)
	for _, set := range b.Sets {
		out.AddSet(set.Clone())
	}
	return out
}

func minus(a, b *mysql.MysqlGTIDSet) *mysql.MysqlGTIDSet {
	out := cloneGTIDs(a)
	for _, set := range b.Sets {
		out.MinusSet(set)
	}
	return out
}

func cloneGTIDs(a *mysql.MysqlGTIDSet) *mysql.MysqlGTIDSet {
	out := &mysql.MysqlGTIDSet{Sets: make(map[string]*mysql.UUIDSet, len(a.Sets))}
	for sid, set := range a.Sets {
		out.Sets[sid] = set.Clone()
	}
	return out
}

func noGTIDs(a *mysql.MysqlGTIDSet) bool { return a == nil || len(a.Sets) == 0 }

type gtidGapKind int

const (
	gapNone gtidGapKind = iota
	// gapPurged: the server no longer has changes that were not read.
	gapPurged
	// gapRewound: the server was reset or restored to an earlier point, and
	// numbers its new changes with GTIDs already read.
	gapRewound
	// gapUnrelated: the server shares no history with the one read before.
	gapUnrelated
)

// gtidPlan is where to resume on a server, or why that needs a person.
type gtidPlan struct {
	start *mysql.MysqlGTIDSet
	// lost is what was read and this server does not have.
	lost *mysql.MysqlGTIDSet
	gap  gtidGapKind
	// fresh is true when the server's binlog positions have nothing to do
	// with those read before, though it may be the same server.
	fresh bool
	// key is what accepting the gap records.
	key string
}

// planGTID decides where a source that has read saved goes on reading srv.
// accepted is the key of the gap a person agreed to continue past, if any.
func planGTID(saved *mysql.MysqlGTIDSet, srv gtidServer, accepted string) gtidPlan {
	has := plus(srv.executed, srv.owned)
	lost := minus(saved, has)
	if _, own := lost.Sets[srv.uuid]; own {
		// Keyed on what was saved, which stays put while the source is
		// stopped; what is lost shrinks as the server writes.
		return orAccepted(gapRewound, "rewound:"+saved.String(), accepted, srv.executed)
	}
	start := minus(saved, lost)
	if noGTIDs(start) {
		return orAccepted(gapUnrelated, movedKey(srv.uuid), accepted, srv.executed)
	}
	if unread := minus(srv.purged, start); !noGTIDs(unread) {
		return orAccepted(gapPurged, "gtid:"+unread.String(), accepted, plus(start, srv.purged))
	}
	return gtidPlan{start: start, lost: lost}
}

// orAccepted is a gap, or the place to continue from once it is accepted.
func orAccepted(gap gtidGapKind, key, accepted string, from *mysql.MysqlGTIDSet) gtidPlan {
	if accepted == key {
		return gtidPlan{start: cloneGTIDs(from), lost: &mysql.MysqlGTIDSet{}, fresh: gap != gapPurged}
	}
	return gtidPlan{gap: gap, key: key}
}

// gtidGap describes plan's gap. oldest is the first binlog the server keeps.
func gtidGap(plan gtidPlan, last mysql.Position, was, now, oldest string) *hermod.ChangesMissing {
	switch plan.gap {
	case gapUnrelated:
		g := serverGap(last, was, now)
		g.Accept = plan.key
		g.Cause = "the database is now another server (" + was + " is now " + now +
			") that shares no transactions with the one Hermod was reading"
		g.Fix = "Check that the source points at the right server. A replica of the old one shares its " +
			"transactions, and the flow goes on there by itself."
		return g
	case gapRewound:
		return &hermod.ChangesMissing{
			Engine:     "mysql",
			LastRead:   positionText(last) + " on " + was,
			OldestKept: "the current position on " + now,
			Cause: "the server went back to an earlier point (a restored backup, or its binary logs were reset), " +
				"so changes made since cannot be told apart from ones already read",
			Accept: plan.key,
			Fix:    "Re-read the tables after restoring or resetting a server that a flow reads.",
		}
	default:
		g := binlogGap(last, oldest)
		g.Accept = plan.key
		if serverMoved(was, now) {
			g.LastRead += " on " + was
			g.Cause = "the database moved to another server (" + was + " is now " + now +
				"), which had already purged binary logs that Hermod had not read"
			g.Fix = "Keep binary logs on the replicas as long as on the primary: set " +
				"binlog_expire_logs_seconds the same on all of them."
		}
		return g
	}
}

// resumeByGTID picks the GTID set to resume from on the server now answering,
// or nil to resume by file and offset. It returns a gap when going on would
// skip changes. The caller holds m.mu.
func (m *MySQLSource) resumeByGTID(ctx context.Context, srv *gtidServer) (*mysql.MysqlGTIDSet, error) {
	saved := m.readGTIDs()
	if noGTIDs(saved) || srv == nil {
		return nil, nil
	}
	plan := planGTID(saved, *srv, m.acceptedGap)
	was := m.server
	if was == "" {
		was = srv.uuid
	}
	if plan.gap != gapNone {
		oldest, err := oldestBinlog(ctx, m.db)
		if err != nil {
			return nil, fmt.Errorf("failed to list the binary logs the server keeps: %w", err)
		}
		return nil, gtidGap(plan, m.ackedPos, was, srv.uuid, oldest)
	}
	if noGTIDs(plan.start) {
		// An accepted reset of a server that has committed nothing since.
		m.ackedPos, m.acks.executed = mysql.Position{}, nil
		return nil, nil
	}
	if !noGTIDs(plan.lost) {
		m.logLocked("WARN", "The new server does not have some changes Hermod already delivered; "+
			"the old server had not replicated them. Destinations may hold rows it does not",
			"was", was, "now", srv.uuid, "gtids", plan.lost.String())
	}
	if serverMoved(was, srv.uuid) {
		m.logLocked("INFO", "The database moved to another server; going on by GTID from the last change read",
			"was", was, "now", srv.uuid)
	}
	if plan.fresh || serverMoved(was, srv.uuid) {
		// The old offsets mean nothing here. The reader reports the new ones
		// as soon as it connects.
		m.ackedPos = mysql.Position{}
	}
	return plan.start, nil
}

// readGTIDs is the set of transactions read and acknowledged, or nil while
// it is not known: see gtidFrom. The caller holds m.mu.
func (m *MySQLSource) readGTIDs() *mysql.MysqlGTIDSet {
	if m.gtidFrom.Name != "" {
		if m.ackedPos.Compare(m.gtidFrom) < 0 {
			return nil
		}
		m.gtidFrom = mysql.Position{}
	}
	return m.acks.executed
}

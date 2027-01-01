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
	"strconv"
	"strings"
	"time"
)

// BlockerKind is what sort of transaction holds a slot back.
type BlockerKind string

const (
	// BlockerSession is a transaction a connected session left open.
	BlockerSession BlockerKind = "session"
	// BlockerPrepared is one left by PREPARE TRANSACTION. It has no session
	// and survives a restart of the server.
	BlockerPrepared BlockerKind = "prepared"
)

// Blocker is the transaction that keeps a slot from moving on.
type Blocker struct {
	Kind BlockerKind `json:"kind"`
	// PID is the session's process id, 0 for a prepared transaction.
	PID int `json:"pid,omitempty"`
	// GID is the name a prepared transaction was given.
	GID      string `json:"gid,omitempty"`
	User     string `json:"user,omitempty"`
	App      string `json:"app,omitempty"`
	Database string `json:"database,omitempty"`
	// State is what the session does, as PostgreSQL words it.
	State string `json:"state,omitempty"`
	// OpenSeconds is how long it has been open; -1 when hidden from the role.
	OpenSeconds float64 `json:"open_seconds"`
}

// pgTransaction is a transaction that has written something and is not over.
type pgTransaction struct {
	PID         int // 0 when prepared
	GID         string
	XID         string
	User        string
	App         string
	Database    string
	State       string
	OpenSeconds float64
}

const (
	// longTransaction is how long a transaction is open before it is named.
	// PostgreSQL moves a slot's restart point only every 15 seconds or so,
	// so one that just began did not cause what is held.
	longTransaction = time.Minute
	// walSegmentBytes is one WAL file at the default size. PostgreSQL
	// removes whole files, so less than one is nothing held.
	walSegmentBytes = 16 << 20
)

// Only a transaction that wrote something has an xid, and only those hold a
// slot back: a long SELECT does not. It may be in any database, as every
// slot decodes the WAL of the whole server. On a standby the sessions are on
// the primary, out of reach. A session's xid, name and database are visible
// to every role; what it does and since when needs pg_read_all_stats.
const pgOldestTransactionSQL = `SELECT pid, gid, xid::text, usr, app, db, state, open_seconds FROM (
	SELECT a.pid, '' AS gid, a.backend_xid AS xid, coalesce(a.usename::text, '') AS usr,
		coalesce(a.application_name, '') AS app, coalesce(a.datname::text, '') AS db,
		coalesce(a.state, '') AS state,
		coalesce(extract(epoch FROM now() - a.xact_start)::float8, -1) AS open_seconds
	FROM pg_stat_activity a WHERE a.backend_xid IS NOT NULL
	UNION ALL
	SELECT 0, p.gid, p.transaction, p.owner::text, '', p.database::text, '',
		extract(epoch FROM now() - p.prepared)::float8
	FROM pg_prepared_xacts p
) t WHERE NOT pg_is_in_recovery() ORDER BY age(xid) DESC LIMIT 1`

func readOldestTransaction(ctx context.Context, tx *sql.Tx) (*pgTransaction, error) {
	var t pgTransaction
	err := tx.QueryRowContext(ctx, pgOldestTransactionSQL).
		Scan(&t.PID, &t.GID, &t.XID, &t.User, &t.App, &t.Database, &t.State, &t.OpenSeconds)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read open transactions: %w", err)
	}
	return &t, nil
}

// holdsBack is whether t, and not the slot's reader, is why sl holds WAL. A
// slot restarts from where the oldest transaction still open began, so with
// one open the reader confirms everything and the slot still does not move.
// A reader that is slow leaves most of the WAL unconfirmed instead.
func (t *pgTransaction) holdsBack(sl pgSlot) bool {
	if t == nil || !sl.Active || sl.Type != "logical" {
		return false
	}
	if sl.HeldBytes < walSegmentBytes || sl.UnconfirmedBytes < 0 || sl.UnconfirmedBytes >= sl.HeldBytes/2 {
		return false
	}
	return t.hidden() || t.open() >= longTransaction
}

func (t *pgTransaction) hidden() bool { return t.OpenSeconds < 0 }

func (t *pgTransaction) open() time.Duration {
	return time.Duration(t.OpenSeconds * float64(time.Second))
}

func (t *pgTransaction) blocker() *Blocker {
	b := &Blocker{Kind: BlockerSession, PID: t.PID, GID: t.GID, User: t.User, App: t.App,
		Database: t.Database, State: t.State, OpenSeconds: t.OpenSeconds}
	if t.PID == 0 {
		b.Kind = BlockerPrepared
	}
	return b
}

// describe names the transaction: "a transaction open for 3 hours: session
// 4242 (user billing, billing-api, database orders), idle in transaction".
func (t *pgTransaction) describe() string {
	age := " open for " + durationText(t.open())
	if t.hidden() {
		age = ""
	}
	if t.PID == 0 {
		return fmt.Sprintf("a prepared transaction%s: %q (user %s, database %s), which waits for COMMIT PREPARED or ROLLBACK PREPARED",
			age, t.GID, t.User, t.Database)
	}
	who := []string{"user " + t.User}
	if t.App != "" {
		who = append(who, t.App)
	}
	if t.Database != "" {
		who = append(who, "database "+t.Database)
	}
	text := fmt.Sprintf("a transaction%s: session %d (%s)", age, t.PID, strings.Join(who, ", "))
	if t.State != "" {
		text += ", " + t.State
	}
	return text
}

// endSQL ends the transaction. The xid is checked with the process id, so
// the command does nothing once that transaction is over, even when another
// session got its process id since.
func (t *pgTransaction) endSQL() string {
	if t.PID == 0 {
		return "ROLLBACK PREPARED " + sqlLiteral(t.GID) + ";"
	}
	return "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE pid = " + strconv.Itoa(t.PID) +
		" AND backend_xid = " + sqlLiteral(t.XID) + "::xid;"
}

func (t *pgTransaction) caution() string {
	if t.PID == 0 {
		return fmt.Sprintf("Run it in the database %q. It throws away what that transaction wrote; "+
			"run COMMIT PREPARED instead to keep it. Check first that the program that prepared it will not finish it.", t.Database)
	}
	return "Better: commit or roll back in the program that opened it. This command closes its session, " +
		"which rolls back everything that transaction wrote."
}

// nameBlocker says on h that t is why the slot does not move on.
func nameBlocker(h *Holder, v slotView, t *pgTransaction) {
	h.BlockedBy = t.blocker()
	if h.State != StateBehind {
		h.Reason += fmt.Sprintf(" %s of WAL stays behind it because of %s.", bytesText(v.HeldBytes), t.describe())
		return
	}
	h.Reason = fmt.Sprintf("The reader keeps up, but %s of WAL waits behind this slot because of %s. "+
		"The slot cannot move past the point where that transaction began, and the WAL grows until it ends.",
		bytesText(v.HeldBytes), t.describe())
	if v.critical {
		h.Reason += nearLimit
	}
	h.Fix, h.Caution = t.endSQL(), t.caution()
}

const statsGrant = "Hermod's role cannot see what other roles' sessions do or since when. To show it, run: GRANT pg_read_all_stats TO <role>;"

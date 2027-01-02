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
	"time"
)

// pgSlot is one row of pg_replication_slots, before any judgement.
type pgSlot struct {
	Name      string
	Type      string // logical or physical
	Plugin    string
	Database  string
	Active    bool
	App       string // application_name of the connected reader
	WALStatus string // reserved, extended, unreserved, lost; "" before PG 13
	HeldBytes int64  // WAL kept behind restart_lsn; -1 unknown
	// UnconfirmedBytes is the WAL its reader has not confirmed yet
	// (confirmed_flush_lsn); -1 unknown, as for a physical slot.
	UnconfirmedBytes int64
	// InactiveSeconds is now() - inactive_since (PG 17+), -1 when the
	// server does not say.
	InactiveSeconds float64
}

// pgSnapshot is what was read from a PostgreSQL server.
type pgSnapshot struct {
	WALLevel  string
	SlotsUsed int
	MaxSlots  int
	// MaxSlotWALKeep is max_slot_wal_keep_size in bytes, -1 or 0 for none.
	MaxSlotWALKeep int64
	// IdleSlotTimeout is idle_replication_slot_timeout (PostgreSQL 18+):
	// a slot nothing reads for this long is invalidated. 0 when off or
	// before 18.
	IdleSlotTimeout time.Duration
	Slots           []pgSlot
	// Oldest is the oldest transaction that has written something and is
	// not over, nil when there is none.
	Oldest *pgTransaction
}

// The columns that came later -- wal_status and safe_wal_size (13),
// inactive_since (17) -- are read through to_jsonb so one query serves every
// supported version. On a standby pg_current_wal_lsn() is an error, so the
// receive position stands in.
const pgSlotsSQL = `SELECT s.slot_name::text, s.slot_type::text, coalesce(s.plugin::text, ''),
	coalesce(s.database::text, ''), s.active,
	coalesce((SELECT a.application_name FROM pg_stat_activity a WHERE a.pid = s.active_pid), ''),
	coalesce(to_jsonb(s)->>'wal_status', ''),
	coalesce(pg_wal_lsn_diff(CASE WHEN pg_is_in_recovery() THEN pg_last_wal_receive_lsn() ELSE pg_current_wal_lsn() END,
		s.restart_lsn)::bigint, -1),
	coalesce(pg_wal_lsn_diff(CASE WHEN pg_is_in_recovery() THEN pg_last_wal_receive_lsn() ELSE pg_current_wal_lsn() END,
		s.confirmed_flush_lsn)::bigint, -1),
	coalesce(extract(epoch FROM now() - (to_jsonb(s)->>'inactive_since')::timestamptz)::float8, -1)
FROM pg_replication_slots s ORDER BY s.slot_name`

const pgSettingsSQL = `SELECT current_setting('wal_level'),
	current_setting('max_replication_slots')::int,
	(SELECT count(*) FROM pg_replication_slots)::int,
	coalesce((SELECT CASE WHEN setting::bigint < 0 THEN -1 ELSE setting::bigint * 1024 * 1024 END
		FROM pg_settings WHERE name = 'max_slot_wal_keep_size'), -1),
	coalesce((SELECT setting::float8 * CASE unit WHEN 'min' THEN 60 WHEN 'ms' THEN 0.001 ELSE 1 END
		FROM pg_settings WHERE name = 'idle_replication_slot_timeout'), 0)`

func readPostgres(ctx context.Context, db *sql.DB) (pgSnapshot, error) {
	var s pgSnapshot
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return s, fmt.Errorf("could not reach the database: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, "SET LOCAL statement_timeout = '5s'"); err != nil {
		return s, fmt.Errorf("could not reach the database: %w", err)
	}
	var idleSeconds float64
	if err := tx.QueryRowContext(ctx, pgSettingsSQL).Scan(&s.WALLevel, &s.MaxSlots, &s.SlotsUsed, &s.MaxSlotWALKeep, &idleSeconds); err != nil {
		return s, fmt.Errorf("read replication settings: %w", err)
	}
	s.IdleSlotTimeout = time.Duration(idleSeconds * float64(time.Second))
	rows, err := tx.QueryContext(ctx, pgSlotsSQL)
	if err != nil {
		return s, fmt.Errorf("read replication slots: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var sl pgSlot
		if err := rows.Scan(&sl.Name, &sl.Type, &sl.Plugin, &sl.Database, &sl.Active, &sl.App,
			&sl.WALStatus, &sl.HeldBytes, &sl.UnconfirmedBytes, &sl.InactiveSeconds); err != nil {
			return s, fmt.Errorf("read replication slots: %w", err)
		}
		s.Slots = append(s.Slots, sl)
	}
	if err := rows.Err(); err != nil {
		return s, fmt.Errorf("read replication slots: %w", err)
	}
	s.Oldest, err = readOldestTransaction(ctx, tx)
	return s, err
}

// hermodSlotPrefix is how Hermod names its slots (the default is
// "hermod_slot"); hermodAppPrefix is the application_name its walsender
// connections carry (pkg/comm/source/postgres).
const (
	hermodSlotPrefix = "hermod"
	hermodAppPrefix  = "hermod-cdc-"
)

func dropSlotSQL(name string) string {
	return "SELECT pg_drop_replication_slot(" + sqlLiteral(name) + ");"
}

func assessPostgres(s pgSnapshot, in Input) Report {
	in = in.normalized()
	r := Report{Engine: EnginePostgres}
	for _, sl := range s.Slots {
		h := assessSlot(sl, s.MaxSlotWALKeep, s.Oldest, in)
		warnIdleTimeout(&h, sl, s.IdleSlotTimeout)
		if h.BlockedBy != nil && s.Oldest.hidden() {
			r.Limited = statsGrant
		}
		r.Holders = append(r.Holders, h)
	}
	r.Notes = pgNotes(s)
	r.finish()
	return r
}

func pgNotes(s pgSnapshot) []string {
	notes := []string{
		"wal_level is " + s.WALLevel,
		fmt.Sprintf("%d of %d replication slots in use", s.SlotsUsed, s.MaxSlots),
	}
	if s.IdleSlotTimeout > 0 {
		notes = append(notes, "idle_replication_slot_timeout is "+durationText(s.IdleSlotTimeout)+
			", so a slot nothing reads for that long is invalidated and its flow must re-read its tables")
	}
	if s.MaxSlotWALKeep > 0 {
		return append(notes, "max_slot_wal_keep_size is "+bytesText(s.MaxSlotWALKeep))
	}
	return append(notes, "max_slot_wal_keep_size is not set, so a slot can keep WAL until the disk is full")
}

// warnIdleTimeout tells how long an unread slot has before PostgreSQL 18
// invalidates it for idleness. Hermod resumes from such a slot only until
// then; after it, the changes in between are gone.
func warnIdleTimeout(h *Holder, sl pgSlot, timeout time.Duration) {
	if timeout <= 0 || sl.Active || sl.WALStatus == "lost" || sl.InactiveSeconds < 0 {
		return
	}
	left := timeout - time.Duration(sl.InactiveSeconds*float64(time.Second))
	// A reader restarting leaves its slot inactive for a moment; that is
	// worth a sentence, not an alert, until the deadline is near.
	if left <= timeout/4 && h.Status == StatusOK {
		h.Status, h.Alert = StatusWarn, true
	}
	h.Reason += " idle_replication_slot_timeout is " + durationText(timeout) + ": unless it is read again within " +
		durationText(max(left, 0)) + ", PostgreSQL invalidates it and the changes since are lost."
}

// slotView is a slot plus everything decided about it, so the rules below
// stay one condition each.
type slotView struct {
	pgSlot
	limit   int64
	owners  []Owner
	flows   []string
	running bool
	hermod  bool
	unread  time.Duration // -1 unknown
	// watched: unread is only as long as Hermod has watched the slot
	// (before PostgreSQL 17), so it may well be longer.
	watched  bool
	pressure bool // holds enough to warn about
	critical bool // about to be invalidated
}

func newSlotView(sl pgSlot, limit int64, in Input) slotView {
	v := slotView{pgSlot: sl, limit: max(limit, 0), owners: in.Owners.Slots[sl.Name], unread: -1}
	v.flows, v.running = flows(v.owners)
	v.hermod = len(v.owners) > 0 || strings.HasPrefix(sl.Name, hermodSlotPrefix) || strings.HasPrefix(sl.App, hermodAppPrefix)
	switch {
	case sl.InactiveSeconds >= 0:
		v.unread = time.Duration(sl.InactiveSeconds * float64(time.Second))
	case !in.InactiveSince[sl.Name].IsZero():
		v.unread = in.Now.Sub(in.InactiveSince[sl.Name])
		v.watched = true
	}
	held := sl.HeldBytes
	// Past max_slot_wal_keep_size PostgreSQL invalidates the slot, so the
	// limit sets the colour: half of it is a warning, 80% is red.
	v.critical = v.limit > 0 && held >= v.limit*80/100
	v.pressure = v.critical || held >= in.Thresholds.WarnBytes || (v.limit > 0 && held >= v.limit/2) ||
		sl.WALStatus == "unreserved"
	return v
}

func (v slotView) severity() Status {
	if v.pressure {
		return StatusErr
	}
	return StatusWarn
}

func assessSlot(sl pgSlot, limit int64, oldest *pgTransaction, in Input) Holder {
	v := newSlotView(sl, limit, in)
	h := Holder{
		Kind: KindLogicalSlot, Name: sl.Name, Database: sl.Database, Client: sl.App,
		HeldBytes: sl.HeldBytes, LimitBytes: v.limit, UnreadSeconds: -1, LeftSeconds: -1,
		Hermod: v.hermod, Owners: v.owners, Facts: slotFacts(v),
	}
	if sl.Type == "physical" {
		h.Kind = KindPhysicalSlot
	}
	switch {
	case sl.WALStatus == "lost":
		lostSlot(&h, v)
	case sl.Active:
		readSlot(&h, v)
		if oldest.holdsBack(sl) {
			nameBlocker(&h, v, oldest)
		}
	default:
		unreadSlot(&h, v, in.Thresholds.StaleAfter)
	}
	return h
}

func slotFacts(v slotView) []Fact {
	facts := []Fact{}
	if v.Plugin != "" {
		facts = append(facts, Fact{"Plugin", v.Plugin})
	}
	if v.Database != "" {
		facts = append(facts, Fact{"Database", v.Database})
	}
	if v.App != "" {
		facts = append(facts, Fact{"Reader", v.App})
	}
	if v.WALStatus != "" {
		facts = append(facts, Fact{"WAL status", v.WALStatus})
	}
	if len(v.flows) > 0 {
		facts = append(facts, Fact{"Hermod flows", strings.Trim(joinNames(v.flows), `"`)})
	}
	return facts
}

func lostSlot(h *Holder, v slotView) {
	h.State, h.Status, h.Alert = StateLost, StatusErr, true
	h.Reason = "PostgreSQL already removed WAL this slot needed, so it can never be read again. " +
		"Whatever read it has missed changes, and the slot still takes one of the server's slots."
	h.Fix = dropSlotSQL(v.Name)
	h.Caution = "Dropping it loses nothing more: its position is already gone."
	if len(v.flows) > 0 {
		h.Caution += " The flows on it (" + joinNames(v.flows) + ") need their tables read again from the start."
	}
}

const nearLimit = " It is close to max_slot_wal_keep_size; past it PostgreSQL invalidates the slot and the changes in between are lost."

func readSlot(h *Holder, v slotView) {
	behind := v.pressure
	if !behind {
		h.State, h.Status = StateReading, StatusOK
		h.Reason = "Read and keeping up."
		return
	}
	h.State, h.Status, h.Alert = StateBehind, StatusWarn, true
	if v.critical {
		h.Status = StatusErr
	}
	reader := "The program reading it"
	if v.App != "" {
		reader = `"` + v.App + `"`
	}
	h.Reason = fmt.Sprintf("%s reads this slot but confirms changes late, so %s of WAL waits behind it.",
		reader, bytesText(v.HeldBytes))
	if v.hermod {
		h.Reason = fmt.Sprintf("Hermod reads this slot but confirms changes late, so %s of WAL waits behind it. "+
			"This is usually a slow or failing sink in %s.", bytesText(v.HeldBytes), orFlow(v.flows))
	}
	if v.critical {
		h.Reason += nearLimit
	}
}

func orFlow(names []string) string {
	if len(names) == 0 {
		return "its flow"
	}
	return joinNames(names)
}

func unreadSlot(h *Holder, v slotView, staleAfter time.Duration) {
	if v.unread >= 0 {
		h.UnreadSeconds = v.unread.Seconds()
	}
	stale := v.unread >= staleAfter || (v.unread < 0 && !v.running)
	if !stale && !v.pressure {
		h.State, h.Status = StateIdle, StatusOK
		h.Reason = "Not read right now, but only briefly: a reader that restarts leaves its slot like this for a moment."
		return
	}
	h.State, h.Status, h.Alert = StateUnread, v.severity(), true
	h.Fix = dropSlotSQL(v.Name)
	since := "No program is reading this slot"
	switch {
	case v.unread >= 0 && v.watched:
		since = "No program has read this slot in the " + durationText(v.unread) + " Hermod has watched it"
	case v.unread >= 0:
		since = "No program has read this slot for " + durationText(v.unread)
	}
	h.Reason = since + ", so PostgreSQL keeps every WAL file written since then, for every database on this server" +
		heldClause(v.HeldBytes) + "."
	h.Reason += " " + whoseSlot(h, v)
}

func heldClause(held int64) string {
	if held < 0 {
		return ""
	}
	return " (" + bytesText(held) + " so far)"
}

// whoseSlot says whose slot it is, sets Orphan and picks the caution that
// goes with dropping it.
func whoseSlot(h *Holder, v slotView) string {
	switch {
	case len(v.owners) == 0 && v.hermod:
		h.Orphan = true
		h.Caution = "Safe to drop: no Hermod source uses it, so nothing will read it again."
		return "Hermod made it, but no Hermod source uses it any more: its flow or source was deleted."
	case len(v.owners) == 0:
		h.Caution = "Dropping it is permanent. If the program that made it still needs it, start that program " +
			"instead; it will catch up and release the WAL. Hermod never drops a slot for you."
		if v.Plugin != "" {
			return "It is not Hermod's: it was made with the " + v.Plugin + " plugin by another program."
		}
		return "It is not Hermod's."
	case len(v.flows) == 0:
		h.Caution = "Drop it only if you will not use this source for change capture again. A new flow on it makes a fresh slot."
		return fmt.Sprintf("It belongs to the Hermod source %q, which no flow uses.", v.owners[0].SourceName)
	case !v.running:
		h.Caution = "Start the flow instead, and it reads the slot and releases the WAL. Dropping it loses every change since the flow stopped."
		return "It belongs to " + joinNames(v.flows) + ", which is stopped."
	default:
		h.Caution = "Do not drop it while the flow should be reading it: open the flow and see why it is not connected."
		return joinNames(v.flows) + " is switched on but is not connected to it."
	}
}

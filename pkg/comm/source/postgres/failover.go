// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package postgres

import (
	"context"
	"strings"

	"github.com/gsoultan/hermod"
)

// queryServer names the server: its system identifier, which a physical
// standby shares with its primary, and its timeline, which a promotion
// moves on.
const queryServer = `SELECT 'system ' || s.system_identifier || ', timeline ' || c.timeline_id
	FROM pg_control_system() s, pg_control_checkpoint() c`

// readServer names the server, or returns "" when it cannot be read: a
// managed service may refuse the control functions, and the check that uses
// this then rests on the slot alone.
func (p *PostgresSource) readServer(ctx context.Context) string {
	var name string
	if err := p.pool.QueryRow(ctx, queryServer).Scan(&name); err != nil {
		p.log("DEBUG", "Could not read the server's identity", "error", err.Error())
		return ""
	}
	return name
}

// rememberServer records the server and slot this source now reads, once
// the slot exists.
func (p *PostgresSource) rememberServer(now string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if now != "" {
		p.server = now
	}
	p.seenSlot = p.slotName
}

// slotVanished reports whether the slot this source read before is gone. A
// slot it never saw is a first run, and a slot it does not keep is dropped
// on every stop, so neither is. Without a saved state, the publication's
// comment says whether the slot read it before (slot_marker.go).
func (p *PostgresSource) slotVanished(ctx context.Context) bool {
	p.mu.Lock()
	persistent, seen := p.persistentSlot, p.seenSlot
	p.mu.Unlock()
	if !persistent {
		return false
	}
	if seen != "" {
		return seen == p.slotName
	}
	return p.publicationRemembersSlot(ctx)
}

// checkSlotVanished returns a gap for a vanished slot nobody has accepted
// losing. The caller has found no slot and is about to create one.
func (p *PostgresSource) checkSlotVanished(ctx context.Context, now string) error {
	if !p.slotVanished(ctx) {
		return nil
	}
	p.mu.Lock()
	was, accepted := p.server, p.acceptedGap
	p.mu.Unlock()
	gap := vanishedSlotGap(p.slotName, was, now)
	if accepted == gap.Key() {
		p.log("WARN", "Creating the replication slot again, as a person accepted the gap",
			"slot", p.slotName, "was", was, "now", now)
		return nil
	}
	return gap
}

// vanishedSlotKey is what a person accepts to start a new slot on server now.
func vanishedSlotKey(slot, now string) string { return "new slot " + slot + " on " + now }

// vanishedSlotGap describes the changes a vanished slot held. Whether the
// server changed decides what to say: a failover, or a slot dropped by hand.
func vanishedSlotGap(slot, was, now string) *hermod.ChangesMissing {
	gap := &hermod.ChangesMissing{
		Engine:     "postgres",
		LastRead:   "slot " + slot + " on " + orUnknown(was),
		OldestKept: "a new slot on " + orUnknown(now),
		Accept:     vanishedSlotKey(slot, now),
	}
	if was != "" && now != "" && was != now {
		gap.Cause = "the database failed over (" + describeMove(was, now) + ") and replication slot " +
			slot + " was not on the new server"
		gap.Fix = "On PostgreSQL 17 or later Hermod creates its slots with failover = true; turn on " +
			"sync_replication_slots on the standby and list it in synchronized_standby_slots on the primary, " +
			"so the standby keeps the slot through a failover. Re-read the tables to recover what changed " +
			"around the switch."
		return gap
	}
	gap.Cause = "replication slot " + slot + " is no longer on the server; it was dropped, or the " +
		"database was restored or failed over"
	gap.Fix = "Drop a persistent slot only together with the flows that read it. Re-read the tables to " +
		"recover what changed while it was gone."
	return gap
}

// describeMove says what changed between two servers. A promoted standby
// keeps its primary's system identifier, so then only the timeline is worth
// naming; the twenty-digit identifier twice over is noise.
func describeMove(was, now string) string {
	wasSystem, wasTimeline, ok1 := strings.Cut(was, ", ")
	nowSystem, nowTimeline, ok2 := strings.Cut(now, ", ")
	if ok1 && ok2 && wasSystem == nowSystem {
		return wasTimeline + " is now " + nowTimeline
	}
	return was + " is now " + now
}

func orUnknown(server string) string {
	if server == "" {
		return "an unidentified server"
	}
	return server
}

// GetState returns the server and slot this source reads, to tell after a
// restart whether the slot vanished. On a shared slot the stream that made
// the slot knows them.
func (p *PostgresSource) GetState() map[string]string {
	src := p
	if hub := p.hubSource(); hub != nil {
		src = hub
	}
	src.mu.Lock()
	defer src.mu.Unlock()
	if src.seenSlot == "" {
		return nil
	}
	state := map[string]string{"slot": src.seenSlot}
	if src.server != "" {
		state["server"] = src.server
	}
	if src.initialLoadPending {
		state[initialLoadStateKey] = initialLoadPendingValue
	}
	if len(src.published) > 0 {
		state[publishedStateKey] = strings.Join(src.published, ",")
	}
	return state
}

// The state entry that records an initial load still to finish.
const (
	initialLoadStateKey     = "initial_load"
	initialLoadPendingValue = "pending"
)

// SetState restores what GetState saved.
func (p *PostgresSource) SetState(state map[string]string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.server, p.seenSlot = state["server"], state["slot"]
	p.initialLoadPending = state[initialLoadStateKey] == initialLoadPendingValue
	p.published = publishedFromState(state[publishedStateKey])
}

var _ hermod.Stateful = (*PostgresSource)(nil)

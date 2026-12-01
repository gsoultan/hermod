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
	"fmt"
	"strings"

	"github.com/gsoultan/hermod"
)

// slotHealth is what pg_replication_slots says about whether a slot can still
// stream. Columns are read through to_jsonb so one query serves every version:
// wal_status arrived in 13, conflicting in 16, invalidation_reason in 17.
type slotHealth struct {
	WALStatus    string
	Invalidation string
	Conflicting  bool
	// Confirmed is the slot's confirmed_flush_lsn, the last change delivered.
	Confirmed string
	// Head is the server's current WAL position, where a new slot would start.
	Head string
}

const querySlotHealth = `
SELECT COALESCE(to_jsonb(s)->>'wal_status', ''),
       COALESCE(to_jsonb(s)->>'invalidation_reason', ''),
       COALESCE((to_jsonb(s)->>'conflicting')::boolean, false),
       COALESCE(s.confirmed_flush_lsn::text, ''),
       (CASE WHEN pg_is_in_recovery() THEN pg_last_wal_replay_lsn() ELSE pg_current_wal_lsn() END)::text
  FROM pg_replication_slots s
 WHERE s.slot_name = $1`

// lost reports whether the slot was invalidated and can never stream again.
func (h slotHealth) lost() bool {
	return h.WALStatus == "lost" || h.Invalidation != "" || h.Conflicting
}

// accepted reports whether a person accepted losing exactly this slot's
// changes; only then may the dead slot be dropped and made again.
func (h slotHealth) accepted(acceptedLSN string) bool {
	return acceptedLSN != "" && acceptedLSN == h.Confirmed
}

func (h slotHealth) cause(slot string) string {
	// PostgreSQL 16 sets conflicting on every invalidated logical slot, so it
	// names the cause only when nothing more specific does.
	why := "it conflicted with recovery on this standby"
	switch {
	case h.WALStatus == "lost" || h.Invalidation == "wal_removed":
		why = "it fell further behind than max_slot_wal_keep_size allows"
	case h.Invalidation != "":
		why = "of " + strings.ReplaceAll(h.Invalidation, "_", " ")
	}
	return fmt.Sprintf("PostgreSQL invalidated replication slot %s because %s, and removed the WAL it held", slot, why)
}

// slotGap describes the changes a lost slot can no longer deliver.
func slotGap(slot string, h slotHealth) *hermod.ChangesMissing {
	return &hermod.ChangesMissing{
		Engine:     "postgres",
		LastRead:   h.Confirmed,
		OldestKept: h.Head,
		Cause:      h.cause(slot),
		Accept:     h.Confirmed,
	}
}

// readSlotHealth reads the slot's state.
func (p *PostgresSource) readSlotHealth(ctx context.Context) (slotHealth, error) {
	var h slotHealth
	err := p.pool.QueryRow(ctx, querySlotHealth, p.slotName).
		Scan(&h.WALStatus, &h.Invalidation, &h.Conflicting, &h.Confirmed, &h.Head)
	return h, err
}

// checkSlotLost returns a ChangesMissing for a lost slot nobody has accepted
// losing, and drops one they have, so ensureReplicationSlot makes it again
// from now. Dropping is the person's choice, made on the flow page: the WAL
// the slot held is already gone, so nothing more is lost by it.
func (p *PostgresSource) checkSlotLost(ctx context.Context) (dropped bool, err error) {
	h, err := p.readSlotHealth(ctx)
	if err != nil || !h.lost() {
		return false, err
	}
	p.mu.Lock()
	acceptedLSN := p.acceptedGap
	p.mu.Unlock()
	if !h.accepted(acceptedLSN) {
		return false, slotGap(p.slotName, h)
	}
	p.log("WARN", "Dropping the lost replication slot to make it again, as a person accepted the gap",
		"slot", p.slotName, "last_confirmed", h.Confirmed)
	if _, err := p.pool.Exec(ctx, "SELECT pg_drop_replication_slot($1)", p.slotName); err != nil {
		return false, fmt.Errorf("failed to drop the lost replication slot %s: %w", p.slotName, err)
	}
	return true, nil
}

// SetAcceptedGap records the last confirmed LSN of a lost slot whose changes
// a person accepted losing. A later loss, from a newer position, is reported
// again.
func (p *PostgresSource) SetAcceptedGap(lsn string) {
	p.mu.Lock()
	p.acceptedGap = strings.TrimSpace(lsn)
	p.mu.Unlock()
}

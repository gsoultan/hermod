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
	"slices"
	"strings"

	"github.com/gsoultan/hermod/pkg/infra/sqlutil"
)

// The source database remembers which slots have read a publication, in the
// publication's comment, so a slot that vanished is noticed even when Hermod's
// own record of it is gone.
//
// Hermod's state says which slot a source read (GetState), and a slot it read
// before that is now missing is a gap. But that state lives in Hermod's
// database: a new control-plane database, a restore of an older backup, or a
// worker that cannot save state all start with none, and a dropped slot then
// looked like a first run. A new slot was made at the WAL head and everything
// written while the old one was gone was skipped, with no word. The comment
// lives beside the slot, survives a Hermod rebuild, and reaches a physical
// standby with the rest of the catalog, so a failover is noticed too.
//
// Writing it needs ownership of the publication, which Hermod has when it made
// the publication. Without it nothing is recorded, and only the state guards.
const slotMarkerPrefix = "Hermod CDC: read through replication slots "

// slotsInMarker lists the slots a publication comment records.
func slotsInMarker(comment string) []string {
	rest, ok := strings.CutPrefix(comment, slotMarkerPrefix)
	if !ok {
		return nil
	}
	var slots []string
	for s := range strings.SplitSeq(rest, ",") {
		if s = strings.TrimSpace(s); s != "" {
			slots = append(slots, s)
		}
	}
	return slots
}

// markerWith returns the comment recording slot as well, and whether it
// changed. A comment someone else wrote is left alone.
func markerWith(comment, slot string) (string, bool) {
	slots := slotsInMarker(comment)
	if comment != "" && slots == nil {
		return comment, false
	}
	if slices.Contains(slots, slot) {
		return comment, false
	}
	slots = append(slots, slot)
	return slotMarkerPrefix + strings.Join(slots, ", "), true
}

const queryPublicationComment = `SELECT COALESCE(obj_description(oid, 'pg_publication'), '')
	FROM pg_publication WHERE pubname = $1`

func (p *PostgresSource) publicationComment(ctx context.Context) (string, error) {
	var comment string
	err := p.pool.QueryRow(ctx, queryPublicationComment, p.publicationName).Scan(&comment)
	return comment, err
}

// markSlotRead records this source's slot in its publication's comment.
// Best effort: a role that does not own the publication cannot comment on it.
func (p *PostgresSource) markSlotRead(ctx context.Context) {
	comment, err := p.publicationComment(ctx)
	if err != nil {
		return
	}
	next, changed := markerWith(comment, p.slotName)
	if !changed {
		return
	}
	quotedPub, err := sqlutil.QuoteIdent("postgres", p.publicationName)
	if err != nil {
		return
	}
	if _, err := p.pool.Exec(ctx, "COMMENT ON PUBLICATION "+quotedPub+" IS "+quoteLiteral(next)); err != nil {
		p.log("DEBUG", "Could not record the replication slot on its publication; a vanished slot is then "+
			"noticed only through Hermod's saved state", "publication", p.publicationName, "error", err.Error())
	}
}

// publicationRemembersSlot reports whether the publication's comment says
// this source's slot read it before.
func (p *PostgresSource) publicationRemembersSlot(ctx context.Context) bool {
	if p.pool == nil {
		return false
	}
	comment, err := p.publicationComment(ctx)
	if err != nil {
		return false
	}
	return slices.Contains(slotsInMarker(comment), p.slotName)
}

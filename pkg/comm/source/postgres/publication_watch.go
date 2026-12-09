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
	"time"

	"github.com/gsoultan/hermod"
)

// A table taken out of the publication, or the publication dropped, while the
// slot keeps going loses every change made to that table in between, and
// nothing anywhere fails.
//
// pgoutput decides what to send from the publication as it stood when each
// change was written, not when it is decoded. So putting the table back later
// does not bring those changes back, and the flow, which went on Running,
// never said a thing: Hermod put the table back on its next start, and the
// changes made while it was out were gone.
//
// The source now remembers which tables it confirmed in the publication (in
// its state, beside the slot) and checks for them on every start and while it
// streams. A table that went missing is a gap: the flow stops, and the
// publication is put right only once a person accepts it. A table added to the
// flow is simply added; it was never published, so nothing was missed.

// publishedStateKey is the state entry listing the tables the publication was
// confirmed to cover.
const publishedStateKey = "published"

// publicationCheckEvery is how often a running stream checks its publication.
const publicationCheckEvery = 30 * time.Second

func publishedFromState(raw string) []string {
	if raw == "" {
		return nil
	}
	return strings.Split(raw, ",")
}

// rememberPublished records the configured tables as published, once the
// publication is known to cover them.
func (p *PostgresSource) rememberPublished() {
	tables := slices.Clone(p.tableList())
	slices.Sort(tables)
	p.mu.Lock()
	p.published = tables
	p.mu.Unlock()
}

// publicationTables lists the tables the publication covers now, each by its
// name and by its schema-qualified name, and whether the publication exists.
func (p *PostgresSource) publicationTables(ctx context.Context) (map[string]bool, bool, error) {
	var exists bool
	if err := p.pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_publication WHERE pubname = $1)",
		p.publicationName).Scan(&exists); err != nil || !exists {
		return nil, false, err
	}
	rows, err := p.pool.Query(ctx, "SELECT schemaname, tablename FROM pg_publication_tables WHERE pubname = $1",
		p.publicationName)
	if err != nil {
		return nil, true, err
	}
	defer rows.Close()
	covered := make(map[string]bool)
	for rows.Next() {
		var schema, table string
		if err := rows.Scan(&schema, &table); err != nil {
			return nil, true, err
		}
		covered[table] = true
		covered[schema+"."+table] = true
	}
	return covered, true, rows.Err()
}

// checkPublication returns a gap when a table this source confirmed in its
// publication is no longer in it, and nobody has accepted that.
func (p *PostgresSource) checkPublication(ctx context.Context) error {
	p.mu.Lock()
	published, accepted := slices.Clone(p.published), p.acceptedGap
	p.mu.Unlock()
	if len(published) == 0 {
		return nil
	}
	covered, exists, err := p.publicationTables(ctx)
	if err != nil {
		// Unknown is not missing: the next check tries again.
		p.log("WARN", "Could not check the publication's tables", "publication", p.publicationName, "error", err)
		return nil //nolint:nilerr // a failed check is retried, never a gap
	}
	var missing []string
	for _, t := range published {
		if !exists || !covered[t] {
			missing = append(missing, t)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	gap := publicationGap(p.publicationName, missing, exists)
	if accepted == gap.Key() {
		p.log("WARN", "Putting the tables back into the publication, as a person accepted the gap",
			"publication", p.publicationName, "tables", strings.Join(missing, ", "))
		return nil
	}
	return gap
}

// publicationGap describes the changes a publication that lost tables did
// not send.
func publicationGap(pub string, missing []string, exists bool) *hermod.ChangesMissing {
	tables := strings.Join(missing, ", ")
	cause := "table " + tables + " was taken out of publication " + pub
	if len(missing) > 1 {
		cause = "tables " + tables + " were taken out of publication " + pub
	}
	if !exists {
		cause = "publication " + pub + " was dropped"
	}
	gap := &hermod.ChangesMissing{
		Engine:     "postgres",
		LastRead:   "publication " + pub + " with " + tables,
		OldestKept: "publication " + pub + " put right",
		Cause:      cause + ", and PostgreSQL does not send a change to a table that was not published when the change was made",
		Fix: "Re-read the tables to recover what changed while they were out. Leave Hermod's publication " +
			"as Hermod sets it; to stop reading a table, remove it from the flow instead.",
		Accept: "publication " + pub + " without " + tables,
	}
	if len(missing) == 1 {
		gap.Table = missing[0]
	}
	return gap
}

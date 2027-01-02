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
	"time"

	"github.com/gsoultan/hermod/pkg/comm/source/oracle"
)

// oraSnapshot is what was read from an Oracle database.
type oraSnapshot struct {
	OldestSCN, CurrentSCN uint64
	OldestAt, CurrentAt   time.Time
	// Times is when the change at each saved SCN was made, for those Oracle
	// still knows.
	Times   map[uint64]time.Time
	Limited string
}

func readOracle(ctx context.Context, db *sql.DB, places []SourcePlace) (oraSnapshot, error) {
	reach, err := oracle.ReadRedoReach(ctx, db)
	if errors.Is(err, oracle.ErrRedoHidden) {
		return oraSnapshot{Limited: "Hermod could not see how far back the redo logs reach, so it cannot warn before a stopped flow loses its place. " +
			"Grant the login SELECT on V_$LOG, V_$ARCHIVED_LOG and V_$DATABASE."}, nil
	}
	if err != nil {
		return oraSnapshot{}, fmt.Errorf("could not read how far back the redo logs reach: %w", err)
	}
	s := oraSnapshot{OldestSCN: reach.OldestSCN, CurrentSCN: reach.CurrentSCN, OldestAt: reach.OldestAt, CurrentAt: reach.CurrentAt, Times: map[uint64]time.Time{}}
	for _, p := range places {
		if scn, ok := oracle.SavedPlace(p.State); ok {
			if at := oracle.SCNTime(ctx, db, scn); !at.IsZero() {
				s.Times[scn] = at
			}
		}
	}
	return s, nil
}

const (
	oracleKeepFix     = "DELETE ARCHIVELOG ALL COMPLETED BEFORE 'SYSDATE-7'; -- in the RMAN backup job, in place of deleting all of it"
	oracleKeepCaution = "Keep enough free space in the archive area for those days: when it is full, the whole database stops."
)

func assessOracle(s oraSnapshot, in Input) Report {
	in = in.normalized()
	r := Report{Engine: EngineOracle, Limited: s.Limited}
	if s.Limited != "" {
		r.finish()
		return r
	}
	redo := Holder{Kind: KindRedoLogs, Name: "Redo logs", State: StateReading, Status: StatusOK, HeldBytes: -1, UnreadSeconds: -1, LeftSeconds: -1,
		Reason: "LogMiner reads the online redo logs and the archived ones. A backup job usually deletes the archived ones, whether or not they were read."}
	if !s.OldestAt.IsZero() && !s.CurrentAt.IsZero() {
		redo.Facts = []Fact{{"Reach back", durationText(s.CurrentAt.Sub(s.OldestAt))}}
	}
	r.Holders = append(r.Holders, redo)
	for _, p := range in.Owners.Places {
		if scn, ok := oracle.SavedPlace(p.State); ok {
			r.Holders = append(r.Holders, placeHolder(p, oracleStanding(s, scn)))
		}
	}
	r.Notes = []string{"Oracle does not say when a backup job will delete archived redo, so Hermod warns by how much of what is kept a flow is behind"}
	r.finish()
	return r
}

func oracleStanding(s oraSnapshot, scn uint64) standing {
	st := standing{fix: oracleKeepFix, caution: oracleKeepCaution}
	at, dated := s.Times[scn]
	dated = dated && !s.CurrentAt.IsZero()
	if dated {
		st.behind = max(s.CurrentAt.Sub(at), 0)
		st.facts = []Fact{{"Last read", durationText(st.behind) + " behind"}}
	}
	if scn < s.OldestSCN {
		st.lost = true
		st.where = "The redo that held the next changes to read was deleted."
		return st
	}
	if scn >= s.CurrentSCN {
		return st
	}
	if dated && !s.OldestAt.IsZero() && s.CurrentAt.After(s.OldestAt) {
		st.used = float64(st.behind) / float64(s.CurrentAt.Sub(s.OldestAt))
		if st.behind >= placeGrace {
			st.where = "The next changes to read were made " + durationText(st.behind) + " ago, and the oldest redo still kept is from " + durationText(s.CurrentAt.Sub(s.OldestAt)) +
				" ago. When archived redo is next deleted, they can go with it."
		}
		return st
	}
	// Oracle dates an SCN for a few days only. Past that the numbers
	// themselves say how far into what is kept the place is, and that it has
	// been there for days.
	st.used = float64(s.CurrentSCN-scn) / float64(s.CurrentSCN-s.OldestSCN)
	st.behind = placeGrace
	st.where = "The next changes to read were made longer ago than Oracle keeps dates for, several days. When archived redo is next deleted, they can go with it."
	return st
}

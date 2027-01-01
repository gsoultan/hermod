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
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/gsoultan/hermod/pkg/comm/source/mongodb"
)

// mongoSnapshot is what was read from a MongoDB replica set.
type mongoSnapshot struct {
	Oplog mongodb.Oplog
	// Limited says the oplog could not be read, and the grant it takes.
	Limited string
}

func readMongo(ctx context.Context, uri string) (mongoSnapshot, error) {
	o, err := mongodb.ReadOplog(ctx, uri)
	if errors.Is(err, mongodb.ErrOplogHidden) {
		return mongoSnapshot{Limited: "Hermod could not see how far back the oplog reaches, so it cannot warn before a stopped flow loses its place. " +
			"Grant the login read on the local database; through mongos it cannot be read at all."}, nil
	}
	if err != nil {
		return mongoSnapshot{}, fmt.Errorf("could not read MongoDB's oplog: %w", err)
	}
	return mongoSnapshot{Oplog: o}, nil
}

const (
	mongoKeepFix     = "db.adminCommand({ replSetResizeOplog: 1, minRetentionHours: 168 }) // 7 days, on each member"
	mongoKeepCaution = "The oplog then grows past its size limit when it has to, so leave disk space for it."
)

// oplogReach is how long a change stays in the oplog: as long as it takes to
// fill it at the rate it was filled so far, or the time the server was told to
// keep, whichever is longer.
func oplogReach(o mongodb.Oplog) time.Duration {
	reach := o.Newest.Sub(o.Oldest)
	if o.SizeBytes > 0 && o.MaxBytes > o.SizeBytes {
		reach = time.Duration(float64(reach) * float64(o.MaxBytes) / float64(o.SizeBytes))
	}
	return max(reach, o.MinKeep)
}

func assessMongo(s mongoSnapshot, in Input) Report {
	in = in.normalized()
	r := Report{Engine: EngineMongoDB, Limited: s.Limited}
	if s.Limited != "" {
		r.finish()
		return r
	}
	o := s.Oplog
	kept := o.Newest.Sub(o.Oldest)
	held := Holder{Kind: KindOplog, Name: "Oplog", State: StateReading, Status: StatusOK, HeldBytes: -1, UnreadSeconds: -1, LeftSeconds: -1,
		Reason: "MongoDB drops the oldest changes in the oplog to make room for new ones, whether or not they were read. It now reaches back " + durationText(kept) + ".",
		Facts:  []Fact{{"Reaches back", durationText(kept)}}}
	if o.SizeBytes > 0 {
		held.HeldBytes = o.SizeBytes
		held.Facts = append(held.Facts, Fact{"Size limit", bytesText(o.MaxBytes)})
	}
	if o.MinKeep > 0 {
		held.Facts = append(held.Facts, Fact{"Kept for at least", strconv.FormatFloat(o.MinKeep.Hours(), 'f', -1, 64) + " hours"})
	}
	r.Holders = append(r.Holders, held)
	for _, p := range in.Owners.Places {
		if at, ok := mongodb.SavedPlace(p.State); ok {
			r.Holders = append(r.Holders, placeHolder(p, mongoStanding(o, at)))
		}
	}
	r.Notes = []string{"MongoDB keeps the oplog by size, not per reader, so a reader that stops does not fill the disk; one that stops for longer than the oplog reaches back loses its place"}
	r.finish()
	return r
}

func mongoStanding(o mongodb.Oplog, at time.Time) standing {
	behind := max(o.Newest.Sub(at), 0)
	s := standing{behind: behind, fix: mongoKeepFix, caution: mongoKeepCaution,
		facts: []Fact{{"Last read", durationText(behind) + " behind"}}}
	// A place at the second of the oldest entry may or may not still be
	// there; the next check says.
	if at.Before(o.Oldest) {
		s.lost = true
		s.where = "The next changes to read were made " + durationText(behind) + " ago, and the oplog now reaches back only " + durationText(o.Newest.Sub(o.Oldest)) + "."
		return s
	}
	reach := oplogReach(o)
	if reach <= 0 {
		return s
	}
	s.used = float64(behind) / float64(reach)
	s.left, s.leftKnown = reach-behind, true
	if behind >= placeGrace {
		s.where = "The next changes to read were made " + durationText(behind) + " ago. At the rate this server is written to, the oplog starts to drop them " + whenText(s.left) + "."
	}
	return s
}

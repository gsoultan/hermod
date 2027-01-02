// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package oracle

import (
	"math"
	"testing"
)

// Which redo is still there decides whether changes are missing and where
// reading can go on, so a hole in the middle counts: LogMiner cannot mine
// across it, whatever older logs remain before it.
func TestOldestMinableSCN(t *testing.T) {
	const open = math.MaxUint64
	tests := []struct {
		name string
		logs []lmLogRange
		want uint64
		ok   bool
	}{
		{"nothing", nil, 0, false},
		{"unbroken", []lmLogRange{{1, 7, 100, 200}, {1, 8, 200, 300}, {1, 9, 300, open}}, 100, true},
		{"out of order", []lmLogRange{{1, 9, 300, open}, {1, 7, 100, 200}, {1, 8, 200, 300}}, 100, true},
		{"a log deleted in the middle", []lmLogRange{{1, 6, 50, 100}, {1, 8, 200, 300}, {1, 9, 300, open}}, 200, true},
		{"the same log archived twice and online", []lmLogRange{{1, 8, 200, 300}, {1, 8, 200, 300}, {1, 9, 300, open}}, 200, true},
		{"RAC: every thread has to be there", []lmLogRange{{1, 8, 100, 300}, {1, 9, 300, open}, {2, 4, 250, open}}, 250, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := oldestMinable(tc.logs)
			if got != tc.want || ok != tc.ok {
				t.Errorf("oldestMinable = %d, %v; want %d, %v", got, ok, tc.want, tc.ok)
			}
		})
	}
}

// The saved position moves with the skip, so a restart does not come back to
// redo that is gone; what was delivered before the gap stays delivered.
func TestSkipToMovesTheSavedPosition(t *testing.T) {
	lm := newLogMiner(nil, "", false)
	lm.setState(lmPosition{Low: 100, CommitSCN: 90, CommitXIDs: []string{"AA"}}.state())
	lm.proc = newLMProcessor(*lm.resume, nil)
	lm.skipTo(500)
	got, ok := lmPositionFromState(lm.getState())
	if !ok || got.Low != 500 || got.CommitSCN != 90 {
		t.Errorf("position after skipping = %+v, %v; want low 500, commit 90", got, ok)
	}
	if lm.proc.boundary != 500 {
		t.Errorf("mining goes on from %d, want 500", lm.proc.boundary)
	}
}

func TestAcceptedGapIsForOneSCN(t *testing.T) {
	src := NewOracleSource("", nil, "", 0, true)
	src.SetLogMiner("", false)
	src.SetAcceptedGap(" 1234 ")
	if !src.lm.acceptedGapAt(1234) {
		t.Error("the accepted SCN is not accepted")
	}
	if src.lm.acceptedGapAt(1235) {
		t.Error("a later gap was accepted along with the first")
	}
	src.SetAcceptedGap("")
	if src.lm.acceptedGapAt(0) {
		t.Error("an empty setting accepted a gap at SCN 0")
	}
}

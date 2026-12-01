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
	"errors"
	"strings"
	"testing"

	"github.com/gsoultan/hermod"
)

// A slot PostgreSQL invalidated (max_slot_wal_keep_size, a standby conflict)
// cannot stream again: START_REPLICATION fails every time, and the engine
// retried that as an outage forever. The changes between its last confirmed
// position and now are gone, which is a gap a person has to resolve.
func TestSlotHealthKnowsALostSlot(t *testing.T) {
	for _, tc := range []struct {
		name string
		h    slotHealth
		lost bool
	}{
		{"reserved", slotHealth{WALStatus: "reserved"}, false},
		{"extended", slotHealth{WALStatus: "extended"}, false},
		{"unreserved still streams", slotHealth{WALStatus: "unreserved"}, false},
		{"before PostgreSQL 13 nothing is reported", slotHealth{}, false},
		{"lost", slotHealth{WALStatus: "lost"}, true},
		{"PostgreSQL 17 invalidation", slotHealth{WALStatus: "reserved", Invalidation: "rows_removed"}, true},
		{"PostgreSQL 16 standby conflict", slotHealth{WALStatus: "reserved", Conflicting: true}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.h.lost(); got != tc.lost {
				t.Errorf("lost() = %v, want %v", got, tc.lost)
			}
		})
	}
}

func TestALostSlotIsAGapAcceptedByItsLastPosition(t *testing.T) {
	h := slotHealth{WALStatus: "lost", Confirmed: "0/1F000A0", Head: "0/3A00010"}
	err := error(slotGap("hermod_orders", h))
	gap, ok := errors.AsType[*hermod.ChangesMissing](err)
	if !ok || !errors.Is(err, hermod.ErrChangesMissing) {
		t.Fatalf("slotGap is not a ChangesMissing: %v", err)
	}
	if gap.Engine != "postgres" || gap.LastRead != "0/1F000A0" || gap.OldestKept != "0/3A00010" || gap.Key() != "0/1F000A0" {
		t.Errorf("gap = %+v", gap)
	}
}

func TestOnlyTheAcceptedLossDropsTheSlot(t *testing.T) {
	h := slotHealth{WALStatus: "lost", Confirmed: "0/1F000A0"}
	if !h.accepted("0/1F000A0") {
		t.Error("the loss a person accepted is not recognised")
	}
	if h.accepted("") || h.accepted("0/0100000") {
		t.Error("a loss nobody accepted would drop the slot")
	}
}

// PostgreSQL 16 marks every invalidated logical slot conflicting, including
// one that lost its WAL, so the cause read "conflicted with recovery on this
// standby" on a primary.
func TestALostSlotOnPostgres16BlamesTheWALLimit(t *testing.T) {
	h := slotHealth{WALStatus: "lost", Conflicting: true}
	if got := h.cause("s"); !strings.Contains(got, "max_slot_wal_keep_size") {
		t.Errorf("cause = %q", got)
	}
}

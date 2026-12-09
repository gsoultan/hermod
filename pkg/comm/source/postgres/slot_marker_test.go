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

import "testing"

// The publication's comment is what remembers a slot when Hermod's own state
// is gone, so a comment a person wrote must survive, and a slot is recorded
// once however often the source starts.
func TestSlotMarker(t *testing.T) {
	for _, tc := range []struct {
		name, comment, slot, want string
		changed                   bool
	}{
		{"an empty comment gets the slot", "", "a", slotMarkerPrefix + "a", true},
		{"a second slot is added", slotMarkerPrefix + "a", "b", slotMarkerPrefix + "a, b", true},
		{"a recorded slot changes nothing", slotMarkerPrefix + "a, b", "b", slotMarkerPrefix + "a, b", false},
		{"someone else's comment is left alone", "orders for the warehouse", "a", "orders for the warehouse", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, changed := markerWith(tc.comment, tc.slot)
			if got != tc.want || changed != tc.changed {
				t.Errorf("markerWith(%q, %q) = %q, %v; want %q, %v", tc.comment, tc.slot, got, changed, tc.want, tc.changed)
			}
		})
	}
	if got := slotsInMarker(slotMarkerPrefix + "a, b"); len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Errorf("slotsInMarker = %v", got)
	}
	if got := slotsInMarker("orders"); got != nil {
		t.Errorf("a comment that is not a marker names no slots: %v", got)
	}
}

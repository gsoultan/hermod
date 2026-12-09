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

// A slot this source never saw, or one it was told not to keep, is simply
// created: a first run, or a non-persistent slot dropped on every stop, is
// not a gap.
func TestANewOrNonPersistentSlotIsNotAGap(t *testing.T) {
	for _, tc := range []struct {
		name       string
		state      map[string]string
		persistent bool
	}{
		{"never seen", nil, true},
		{"another slot was seen", map[string]string{"slot": "some_other_slot", "server": "x"}, true},
		{"not persistent", map[string]string{"slot": "slot_gone_slot", "server": "x"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &PostgresSource{slotName: "slot_gone_slot", persistentSlot: tc.persistent}
			if tc.state != nil {
				s.SetState(tc.state)
			}
			if s.slotVanished(t.Context()) {
				t.Error("reported as a vanished slot")
			}
		})
	}
}

func TestVanishedSlotGapNamesAFailover(t *testing.T) {
	const a, b = "system 1, timeline 1", "system 1, timeline 2"
	failover := vanishedSlotGap("s", a, b)
	if !errors.Is(failover, hermod.ErrChangesMissing) || !strings.Contains(failover.Cause, "failed over") ||
		!strings.Contains(failover.Fix, "failover = true") {
		t.Errorf("a new timeline: %+v", failover)
	}
	if !strings.Contains(failover.Cause, "(timeline 1 is now timeline 2)") {
		t.Errorf("a promoted standby keeps the system identifier, so only the timeline is named: %q", failover.Cause)
	}
	moved := vanishedSlotGap("s", a, "system 9, timeline 1")
	if !strings.Contains(moved.Cause, "system 1, timeline 1 is now system 9, timeline 1") {
		t.Errorf("another system: %q", moved.Cause)
	}
	dropped := vanishedSlotGap("s", a, a)
	if strings.Contains(dropped.Cause, "failed over (") || dropped.Fix == "" {
		t.Errorf("the same server: %+v", dropped)
	}
	// The key is what the flow page stores to continue; it must not move
	// while the person decides.
	if failover.Key() != vanishedSlotGap("s", a, b).Key() || failover.Key() == dropped.Key() {
		t.Errorf("keys %q and %q", failover.Key(), dropped.Key())
	}
}

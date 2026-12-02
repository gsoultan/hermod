// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package cron

import (
	"testing"
	"time"
)

// The canvas counts down to the next run between runs of a schedule, so it
// needs the times the schedule fires next, read the way the source reads it.
func TestNextRunsReadsTheScheduleAsTheSourceDoes(t *testing.T) {
	after := time.Date(2026, 12, 2, 1, 31, 30, 0, time.UTC)
	got, err := NextRuns("*/5 * * * *", after, 2)
	if err != nil {
		t.Fatal(err)
	}
	want := []time.Time{
		time.Date(2026, 12, 2, 1, 35, 0, 0, time.UTC),
		time.Date(2026, 12, 2, 1, 40, 0, 0, time.UTC),
	}
	if len(got) != 2 || !got[0].Equal(want[0]) || !got[1].Equal(want[1]) {
		t.Fatalf("NextRuns = %v, want %v", got, want)
	}
}

func TestNextRunsAcceptsDescriptors(t *testing.T) {
	after := time.Date(2026, 12, 2, 1, 31, 0, 0, time.UTC)
	got, err := NextRuns("@every 90s", after, 1)
	if err != nil || len(got) != 1 || !got[0].Equal(after.Add(90*time.Second)) {
		t.Fatalf("NextRuns(@every 90s) = %v, %v", got, err)
	}
}

func TestNextRunsRefusesABadSchedule(t *testing.T) {
	if _, err := NextRuns("every five minutes", time.Now(), 1); err == nil {
		t.Fatal("want an error for a schedule cron cannot read")
	}
}

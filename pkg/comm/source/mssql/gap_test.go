// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package mssql

import "testing"

func lsn(b ...byte) []byte { return b }

// SQL Server's cleanup job deletes changes older than its retention (three
// days by default). The source used to move its start up to the oldest
// change still kept whenever it found itself behind it, so a flow stopped
// for a long weekend resumed with three days of changes silently missing.
// It now reports the gap, and only skips it once a person has accepted it.
func TestResumeReportsAGapInsteadOfSkippingIt(t *testing.T) {
	cases := []struct {
		name                   string
		last, oldest, accepted []byte
		want                   resumePoint
	}{
		{"never read: start at the oldest change kept", nil, lsn(5), nil, resumeAtOldest},
		{"read up to a change still kept: carry on after it", lsn(7), lsn(5), nil, resumeAfterLast},
		{"the last change read is the oldest kept", lsn(5), lsn(5), nil, resumeAfterLast},
		{"cleanup removed changes after the last read", lsn(3), lsn(5), nil, resumeMissing},
		{"a person accepted this gap", lsn(3), lsn(5), lsn(5), resumeAtOldest},
		{"accepted a gap, then cleanup ran again", lsn(3), lsn(9), lsn(5), resumeMissing},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := resume(tc.last, tc.oldest, tc.accepted); got != tc.want {
				t.Fatalf("resume = %v, want %v", got, tc.want)
			}
		})
	}
}

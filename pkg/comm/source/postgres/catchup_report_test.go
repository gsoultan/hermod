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

// A stream reading WAL retained for its slot logged "CDC connected, awaiting
// changes" every 30 seconds, the same line as an idle one. In production the
// slot was 12 GB behind and the log said the flow was simply quiet, so nobody
// could tell a catch-up from a hang. The line must name the catch-up and how
// far it has to go.
func TestStreamHeartbeatNamesACatchUp(t *testing.T) {
	tests := []struct {
		name   string
		behind int64
		known  bool
		want   string
	}{
		{name: "level with the server is idle", behind: 0, known: true, want: heartbeatIdle},
		{name: "a few records behind is still idle", behind: 4 << 20, known: true, want: heartbeatIdle},
		{name: "a WAL segment or more behind is catching up", behind: 16 << 20, known: true, want: heartbeatCatchingUp},
		{name: "gigabytes behind is catching up", behind: 12 << 30, known: true, want: heartbeatCatchingUp},
		{name: "an unknown distance is not claimed as a catch-up", behind: 12 << 30, known: false, want: heartbeatIdle},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := streamHeartbeat(tc.behind, tc.known); got != tc.want {
				t.Errorf("streamHeartbeat(%d, %v) = %q, want %q", tc.behind, tc.known, got, tc.want)
			}
		})
	}
}

func TestFormatWALBytes(t *testing.T) {
	tests := []struct {
		in   int64
		want string
	}{
		{0, "0 B"},
		{512, "512 B"},
		{16 << 20, "16.0 MB"},
		{13304000000, "12.4 GB"},
	}
	for _, tc := range tests {
		if got := formatWALBytes(tc.in); got != tc.want {
			t.Errorf("formatWALBytes(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

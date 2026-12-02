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

// A transaction larger than logical_decoding_work_mem is spilled to disk and
// replayed whole, in one step, when its commit is decoded. Before PostgreSQL 15
// the walsender reads no client message during that replay, so a request for a
// reply goes unanswered and the stream is silent for as long as the replay
// takes: hours, for a bulk load. The silence watchdog then rebuilt the
// workflow, and the new stream decoded the same transaction from the start, so
// it never got past it. A walsender that is on the CPU or reading WAL and spill
// files is serving the stream, and that silence must not count against it.
func TestWalsenderBusyDecoding(t *testing.T) {
	tests := []struct {
		name      string
		found     bool
		waitType  string
		waitEvent string
		want      bool
	}{
		{name: "on the CPU decoding", found: true, want: true},
		{name: "reading WAL", found: true, waitType: "IO", waitEvent: "WALRead", want: true},
		{name: "reading a spill file", found: true, waitType: "IO", waitEvent: "ReorderBufferRead", want: true},
		{name: "blocked writing to a client that is not reading", found: true, waitType: "Client", waitEvent: "WalSenderWriteData", want: false},
		{name: "idle waiting for new WAL", found: true, waitType: "Client", waitEvent: "WalSenderWaitForWal", want: false},
		{name: "idle in its main loop", found: true, waitType: "Activity", waitEvent: "WalSenderMain", want: false},
		{name: "waiting on a lock", found: true, waitType: "Lock", waitEvent: "transactionid", want: false},
		{name: "no walsender for this connection", found: false, want: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := walsenderBusy(tc.found, tc.waitType, tc.waitEvent); got != tc.want {
				t.Errorf("walsenderBusy(%v, %q, %q) = %v, want %v", tc.found, tc.waitType, tc.waitEvent, got, tc.want)
			}
		})
	}
}

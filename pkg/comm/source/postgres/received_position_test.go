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
	"encoding/binary"
	"testing"

	"github.com/gsoultan/caduceus/replication"
)

// xlogData wraps a pgoutput message in an XLogData CopyData body that starts
// at start in the WAL.
func xlogData(start replication.LSN, msg []byte) []byte {
	out := []byte{replication.XLogData}
	out = binary.BigEndian.AppendUint64(out, uint64(start))
	out = binary.BigEndian.AppendUint64(out, uint64(start))
	out = binary.BigEndian.AppendUint64(out, 0)
	return append(out, msg...)
}

func beginMessage(final replication.LSN) []byte {
	out := binary.BigEndian.AppendUint64([]byte{'B'}, uint64(final))
	out = binary.BigEndian.AppendUint64(out, 0)
	return binary.BigEndian.AppendUint32(out, 7)
}

func commitMessage(commit, end replication.LSN) []byte {
	out := binary.BigEndian.AppendUint64([]byte{'C', 0}, uint64(commit))
	out = binary.BigEndian.AppendUint64(out, uint64(end))
	return binary.BigEndian.AppendUint64(out, 0)
}

// The received position, which is confirmed once nothing delivered is
// outstanding, used to be a record's start plus the length of its decoded
// message. That is not a WAL position: a change with a large value moved it
// past transactions that had not been sent yet, and confirming it let the
// server skip them on the next start. Only positions the server reported may
// be received: a record's own start, and a Commit's end.
func TestReceivedPositionIsAWALPosition(t *testing.T) {
	s := NewPostgresSource("postgres://user:pass@localhost:5432/db", "slot", "pub", nil, true, "", 0)

	if err := s.handleCopyData(t.Context(), nil, xlogData(0x1000, beginMessage(0x2000))); err != nil {
		t.Fatal(err)
	}
	if got := s.snapshotLastReceivedLSN(); got != 0x1000 {
		t.Errorf("after Begin at 0/1000, received = %s, want 0/1000", got)
	}

	if err := s.handleCopyData(t.Context(), nil, xlogData(0x2000, commitMessage(0x1ff0, 0x2000))); err != nil {
		t.Fatal(err)
	}
	if got := s.snapshotLastReceivedLSN(); got != 0x2000 {
		t.Errorf("after Commit ending at 0/2000, received = %s, want 0/2000", got)
	}
}

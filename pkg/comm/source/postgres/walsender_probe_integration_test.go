// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

//go:build integration

package postgres

import (
	"testing"
	"time"
)

// The probe must find the walsender behind the source's own stream, or a
// replay that is busy decoding would still be restarted. backend_type and the
// PID it is matched on are PostgreSQL's, so only a real server can show it.
func TestWalsenderStateFindsTheStreamsOwnWalsender(t *testing.T) {
	f := newCDCFixture(t)
	f.start(t, t.Context(), true)

	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		// On a shared slot the stream, and its connection, belong to the hub.
		stream := f.source
		if hub := f.source.hubSource(); hub != nil {
			stream = hub
		}
		stream.mu.Lock()
		conn := stream.replConn
		stream.mu.Unlock()
		if conn != nil {
			found, waitType, waitEvent, err := stream.walsenderState(t.Context(), conn)
			if err != nil {
				t.Fatalf("walsenderState: %v", err)
			}
			if !found {
				t.Fatal("the stream's own walsender was not found, so a busy replay would be restarted")
			}
			if walsenderBusy(found, waitType, waitEvent) {
				t.Logf("idle stream reported busy (%q, %q); acceptable only while it is still starting", waitType, waitEvent)
			}
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("the stream did not start; %s", f.why())
}

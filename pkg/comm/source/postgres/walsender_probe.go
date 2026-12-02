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
	"context"
	"errors"
	"time"

	"github.com/gsoultan/caduceus"
	"github.com/gsoultan/caduceus/wire"
)

// walsenderBusy reports whether the server process behind a silent stream is
// still working for it: on the CPU (no wait event) or reading WAL and spill
// files. A walsender waiting on its client, idle, or on a lock is not.
//
// It matters for one case a request for a reply cannot cover. A transaction
// larger than logical_decoding_work_mem is replayed whole at its commit, and
// before PostgreSQL 15 the walsender reads no client message while it does.
// That silence lasts as long as the replay, and restarting the stream starts
// the same replay over.
func walsenderBusy(found bool, waitType string) bool {
	if !found {
		return false
	}
	return waitType == "" || waitType == "IO"
}

// silenceProbeAfter is how long a stream must be silent before the source asks
// the server, over its metadata connection, whether its walsender is working.
func (p *PostgresSource) silenceProbeAfter() time.Duration {
	return 2 * p.standbyEvery()
}

// probeSilentWalsender asks the server what the walsender behind a silent
// stream is doing, and counts the stream as alive while it is busy decoding.
// It does nothing when the stream is not silent or the answer is unavailable:
// an unknown state must never keep a dead stream looking alive.
func (p *PostgresSource) probeSilentWalsender(ctx context.Context, conn *wire.Conn) {
	last := p.LastStreamActivity()
	if last.IsZero() || time.Since(last) < p.silenceProbeAfter() {
		return
	}
	found, waitType, waitEvent, err := p.walsenderState(ctx, conn)
	if err != nil || !walsenderBusy(found, waitType) {
		return
	}
	p.noteStreamActivity()
	if time.Since(p.lastDecodingLog) < idleHeartbeatLogInterval {
		return
	}
	p.lastDecodingLog = time.Now()
	p.log("INFO", "CDC decoding: the server is working through a large transaction and sends nothing until it is done",
		"slot", p.slotName, "wait_event", waitEvent, "silent_for", time.Since(last).Round(time.Second).String(),
		"last_received_lsn", p.snapshotLastReceivedLSN().String())
}

// walsenderState reads the wait event of the walsender serving conn. found is
// false when no walsender has conn's backend PID.
func (p *PostgresSource) walsenderState(ctx context.Context, conn *wire.Conn) (found bool, waitType, waitEvent string, err error) {
	p.mu.Lock()
	pool := p.pool
	p.mu.Unlock()
	if pool == nil || conn == nil {
		return false, "", "", errors.New("no connection to ask the server with")
	}
	queryCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var wt, we *string
	err = pool.QueryRow(queryCtx,
		`SELECT wait_event_type, wait_event FROM pg_stat_activity WHERE pid = $1 AND backend_type = 'walsender'`,
		int32(conn.PID())).Scan(&wt, &we)
	if errors.Is(err, caduceus.ErrNoRows) {
		return false, "", "", nil
	}
	if err != nil {
		return false, "", "", err
	}
	return true, deref(wt), deref(we), nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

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
	"fmt"
	"time"

	"github.com/gsoultan/caduceus/replication"
)

const (
	heartbeatIdle       = "CDC connected, awaiting changes"
	heartbeatCatchingUp = "CDC catching up: the server is reading WAL kept for the slot, " +
		"and changes for this flow arrive as it reaches them"
)

// catchUpReportBytes is how far behind the server's WAL a stream must be before
// its heartbeat calls it a catch-up: one default WAL segment. Less than that is
// the ordinary distance to the newest records.
const catchUpReportBytes = 16 << 20

// streamHeartbeat picks the periodic line for a stream that delivered nothing
// in the last interval. behind is how many bytes of WAL the stream has still to
// read, and known is false when that could not be measured.
func streamHeartbeat(behind int64, known bool) string {
	if known && behind >= catchUpReportBytes {
		return heartbeatCatchingUp
	}
	return heartbeatIdle
}

// formatWALBytes renders a WAL distance for a log line.
func formatWALBytes(n int64) string {
	const unit = 1 << 10
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	value, prefix := float64(n), ""
	for _, p := range []string{"KB", "MB", "GB", "TB"} {
		value /= unit
		prefix = p
		if value < unit {
			break
		}
	}
	return fmt.Sprintf("%.1f %s", value, prefix)
}

// walBehind measures how much WAL the server holds past read. On a standby the
// newest WAL is the replayed position, since pg_current_wal_lsn errors there.
func (p *PostgresSource) walBehind(ctx context.Context, read replication.LSN) (int64, bool) {
	p.mu.Lock()
	pool := p.pool
	p.mu.Unlock()
	if pool == nil || read == 0 {
		return 0, false
	}
	queryCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var behind int64
	err := pool.QueryRow(queryCtx, `SELECT pg_wal_lsn_diff(
		CASE WHEN pg_is_in_recovery() THEN pg_last_wal_replay_lsn() ELSE pg_current_wal_lsn() END,
		$1::pg_lsn)::bigint`, read.String()).Scan(&behind)
	if err != nil {
		return 0, false
	}
	return max(behind, 0), true
}

// logStreamHeartbeat writes the periodic line for a stream with nothing to
// deliver, telling a catch-up through retained WAL apart from an idle stream.
func (p *PostgresSource) logStreamHeartbeat(ctx context.Context) {
	read := p.snapshotLastReceivedLSN()
	behind, known := p.walBehind(ctx, read)
	line := streamHeartbeat(behind, known)
	kv := []any{"slot", p.slotName, "publication", p.publicationName, "last_received_lsn", read.String()}
	if line == heartbeatCatchingUp {
		kv = append(kv, "behind", formatWALBytes(behind))
	}
	p.log("INFO", line, kv...)
}

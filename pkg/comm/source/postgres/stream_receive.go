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
	"time"

	"github.com/gsoultan/caduceus/wire"
)

// receiveStream reads the next message of a streaming replication connection,
// waiting no later than deadline (zero for none) and no longer than ctx lives.
//
// It returns the message's kind and body; the body aliases the connection's
// read buffer and is valid only until the next receive. When the wait ends
// with no message, kind is 0, and err is nil if deadline passed (time for the
// next standby update) or ctx's error if ctx ended.
//
// Either way the connection stays usable. That is the point of this function,
// and why it does not use wire.Conn.Watch: a guard closes the connection when
// its context ends, and a stopping stream still has two things to do on it —
// read on to the Commit of the transaction it stopped inside
// (receiveOpenCommit) and confirm the final position (confirmFinalPosition).
// A deadline only interrupts the read; the bytes already buffered stay, and
// the next receive returns the same message whole.
func receiveStream(ctx context.Context, conn *wire.Conn, deadline time.Time) (byte, []byte, error) {
	if err := ctx.Err(); err != nil {
		return 0, nil, err
	}
	if d, ok := ctx.Deadline(); ok && (deadline.IsZero() || d.Before(deadline)) {
		deadline = d
	}
	netConn := conn.NetConn()
	_ = netConn.SetReadDeadline(deadline)
	interrupted := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(interrupted)
		_ = netConn.SetReadDeadline(time.Unix(1, 0))
	})

	kind, body, err := conn.Receive()

	// Stopped before the deadline is cleared: an AfterFunc already running
	// could otherwise put it back into the past after the clear, and the next
	// receive would fail at once.
	if !stop() {
		<-interrupted
	}
	if !conn.IsClosed() {
		_ = netConn.SetReadDeadline(time.Time{})
	}
	switch {
	case err == nil:
		return kind, body, nil
	case !wire.IsTimeout(err):
		return 0, nil, err
	case ctx.Err() != nil:
		return 0, nil, ctx.Err()
	default:
		return 0, nil, nil
	}
}

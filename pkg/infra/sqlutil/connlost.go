// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package sqlutil

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"net"
	"syscall"
	"time"
)

// lostStates are the SQLSTATEs with which a server ends a session it had
// accepted.
var lostStates = map[string]bool{
	"08000": true, // connection_exception
	"08003": true, // connection_does_not_exist
	"08006": true, // connection_failure
	"57P01": true, // admin_shutdown
	"57P02": true, // crash_shutdown
}

// ConnectionLost reports whether err means an open connection to the database
// went away: reset, closed, or its session ended by the server. The statement
// that got it may or may not have run.
//
// A connection that could not be opened is not lost, and neither is one that
// ran out of time or was cancelled. It is read from error types and codes,
// never from the message text.
func ConnectionLost(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var s sqlStater
	if errors.As(err, &s) {
		return lostStates[s.SQLState()]
	}
	if op, ok := errors.AsType[*net.OpError](err); ok {
		// Any other failed read or write, and not only ECONNRESET: Windows
		// reports a reset under a code of its own.
		return op.Op != "dial" && !op.Timeout()
	}
	for _, gone := range []error{driver.ErrBadConn, io.EOF, io.ErrUnexpectedEOF, net.ErrClosed, syscall.ECONNRESET, syscall.EPIPE} {
		if errors.Is(err, gone) {
			return true
		}
	}
	return false
}

// livePingTimeout bounds the check of one connection in LiveConn.
const livePingTimeout = 3 * time.Second

// LiveConn takes a connection from db that has just answered a ping, closing
// the ones that do not. It is for after a connection was found dead: whatever
// dropped that one while it was idle has usually dropped the others in the
// pool too, and they look healthy until something is sent on them, so simply
// asking the pool again tends to give another dead one.
//
// The caller closes the connection to return it to the pool.
func LiveConn(ctx context.Context, db *sql.DB) (*sql.Conn, error) {
	var last error
	// Every idle connection may be dead, and then one is opened. One more
	// than that allows for a connection that another caller put back.
	for range db.Stats().Idle + 2 {
		conn, err := db.Conn(ctx)
		if err != nil {
			return nil, err
		}
		if last = pingConn(ctx, conn); last == nil {
			return conn, nil
		}
		// ErrBadConn from Raw is how database/sql is told to close a
		// connection rather than keep it.
		_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		_ = conn.Close()
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	return nil, last
}

func pingConn(ctx context.Context, conn *sql.Conn) error {
	ctx, cancel := context.WithTimeout(ctx, livePingTimeout)
	defer cancel()
	return conn.PingContext(ctx)
}

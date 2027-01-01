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
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"syscall"
	"testing"
)

type stateErr string

func (s stateErr) Error() string    { return "localised text" }
func (s stateErr) SQLState() string { return string(s) }

func TestConnectionLost(t *testing.T) {
	for _, c := range []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"reset by peer", &net.OpError{Op: "read", Err: os.NewSyscallError("read", syscall.ECONNRESET)}, true},
		{"broken pipe", &net.OpError{Op: "write", Err: os.NewSyscallError("write", syscall.EPIPE)}, true},
		{"closed by the server", fmt.Errorf("wire: %w", io.ErrUnexpectedEOF), true},
		{"eof", io.EOF, true},
		{"discarded by the driver", driver.ErrBadConn, true},
		{"admin_shutdown", stateErr("57P01"), true},
		{"crash_shutdown", stateErr("57P02"), true},
		{"connection_failure", stateErr("08006"), true},
		{"could not connect", &net.OpError{Op: "dial", Err: syscall.ECONNREFUSED}, false},
		{"timed out", &net.OpError{Op: "read", Err: os.ErrDeadlineExceeded}, false},
		{"our own deadline", context.DeadlineExceeded, false},
		{"stopped", fmt.Errorf("%w: %w", context.Canceled, io.EOF), false},
		{"syntax error", stateErr("42601"), false},
		{"protocol violation", stateErr("08P01"), false},
		{"text only", errors.New("connection reset by peer"), false},
	} {
		if got := ConnectionLost(c.err); got != c.want {
			t.Errorf("%s: ConnectionLost = %v, want %v", c.name, got, c.want)
		}
	}
}

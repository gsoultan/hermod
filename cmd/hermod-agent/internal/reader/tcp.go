// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package reader

import (
	"context"
	"errors"
	"io"
	"net"
	"sync"
	"time"

	"github.com/gsoultan/hermod/cmd/hermod-agent/internal/framing"
)

// TCPClientOpener connects to a LAN device at address.
func TCPClientOpener(address string) Opener {
	return func(ctx context.Context) (io.ReadCloser, string, error) {
		d := net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
		conn, err := d.DialContext(ctx, "tcp", address)
		if err != nil {
			return nil, "", err
		}
		return conn, address, nil
	}
}

// maxListenConns bounds the connections one TCP-listen device keeps open.
// Each costs a goroutine and its read buffers, and anyone on the LAN can
// connect; past this, new connections are closed at once.
const maxListenConns = 64

// RunListener accepts connections on ln until ctx ends, framing each one
// separately so two devices writing at once never mix their bytes. A
// connection's port is the address it came from. ln is closed on return.
//
// An Accept error other than the listener closing, such as running out of
// file descriptors, is waited out with backoff, as net/http does, rather
// than ending the device's reader for good.
func RunListener(ctx context.Context, ln net.Listener, cfg Config) {
	var wg sync.WaitGroup
	stop := context.AfterFunc(ctx, func() { _ = ln.Close() })
	defer stop()
	defer func() { _ = ln.Close() }()
	defer wg.Wait()
	slots := make(chan struct{}, maxListenConns)
	cfg.status(StatusReading, nil)
	var wait time.Duration
	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return
			}
			cfg.status(StatusDisconnected, err)
			wait = min(max(2*wait, 5*time.Millisecond), time.Second)
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			cfg.status(StatusReading, nil)
			continue
		}
		wait = 0
		select {
		case slots <- struct{}{}:
		default:
			_ = conn.Close()
			continue
		}
		fr, err := framing.New(cfg.Framing)
		if err != nil {
			<-slots
			_ = conn.Close()
			cfg.status(StatusDisconnected, err)
			return
		}
		wg.Go(func() {
			defer func() { <-slots }()
			_, _ = readConn(ctx, conn, conn.RemoteAddr().String(), fr, &cfg)
		})
	}
}

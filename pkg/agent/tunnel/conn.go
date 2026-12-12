// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

// Package tunnel carries hermod-agent's gRPC stream inside a WebSocket, for
// networks that pass only HTTP: a Cloudflare Tunnel's public hostname (which
// does not carry gRPC), a reverse proxy that speaks HTTP/1.1 to its origin, or
// a corporate proxy. The gRPC conversation is unchanged; only the bytes
// travel in WebSocket binary messages instead of on a TCP connection of
// their own. TLS is the WebSocket's (wss), so the gRPC inside is plain.
//
// Both ends import it: hermod-agent to dial, Hermod to accept. It is part of
// the wire contract, like pkg/agent/proto, and depends on nothing of Hermod.
package tunnel

import (
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

// Path is where Hermod's HTTP server accepts the tunnel.
const Path = "/api/agent-tunnel"

// Subprotocol names this use of the WebSocket. The server refuses a
// connection that does not offer it, so nothing else lands on the gRPC
// server by accident.
const Subprotocol = "hermod-agent.grpc.v1"

// Conn is a WebSocket seen as a byte stream: each Write is one binary
// message, and Read returns the messages' bytes in order. Read and Write may
// be used at once from two goroutines, as gRPC does.
type Conn struct {
	ws *websocket.Conn

	rmu sync.Mutex
	r   io.Reader // the message being read

	wmu sync.Mutex
	// wdl is the write deadline. gorilla keeps its own in a plain field
	// and applies it on every write, so it is only handed over under wmu.
	wdl       atomic.Pointer[time.Time]
	closeOnce sync.Once
	closeErr  error
}

var _ net.Conn = (*Conn)(nil)

// New wraps ws. The Conn owns it from now on.
func New(ws *websocket.Conn) *Conn { return &Conn{ws: ws} }

// Read reads from the current message, moving to the next when it ends.
// The peer closing the WebSocket is io.EOF.
func (c *Conn) Read(p []byte) (int, error) {
	c.rmu.Lock()
	defer c.rmu.Unlock()
	for {
		if c.r == nil {
			mt, r, err := c.ws.NextReader()
			if err != nil {
				return 0, readErr(err)
			}
			if mt != websocket.BinaryMessage {
				continue // a stray text message carries no stream bytes
			}
			c.r = r
		}
		n, err := c.r.Read(p)
		if errors.Is(err, io.EOF) {
			c.r = nil
			if n > 0 {
				return n, nil
			}
			continue
		}
		return n, readErr(err)
	}
}

// readErr turns a WebSocket close into the io.EOF a stream reader expects.
func readErr(err error) error {
	if websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
		return io.EOF
	}
	return err
}

// Write sends p as one binary message.
func (c *Conn) Write(p []byte) (int, error) {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	var dl time.Time
	if t := c.wdl.Load(); t != nil {
		dl = *t
	}
	_ = c.ws.SetWriteDeadline(dl)
	if err := c.ws.WriteMessage(websocket.BinaryMessage, p); err != nil {
		return 0, err
	}
	return len(p), nil
}

// closeWait bounds the close message, so a dead peer cannot hold Close.
const closeWait = time.Second

// Close says goodbye and closes the connection. It is safe to call more than
// once and from any goroutine.
func (c *Conn) Close() error {
	c.closeOnce.Do(func() {
		msg := websocket.FormatCloseMessage(websocket.CloseNormalClosure, "")
		_ = c.ws.WriteControl(websocket.CloseMessage, msg, time.Now().Add(closeWait))
		c.closeErr = c.ws.Close()
	})
	return c.closeErr
}

// LocalAddr is the WebSocket's local address.
func (c *Conn) LocalAddr() net.Addr { return c.ws.LocalAddr() }

// RemoteAddr is the WebSocket's peer: behind a proxy, the proxy.
func (c *Conn) RemoteAddr() net.Addr { return c.ws.RemoteAddr() }

// SetDeadline sets both deadlines.
func (c *Conn) SetDeadline(t time.Time) error {
	return errors.Join(c.SetReadDeadline(t), c.SetWriteDeadline(t))
}

// SetReadDeadline sets the read deadline.
func (c *Conn) SetReadDeadline(t time.Time) error { return c.ws.SetReadDeadline(t) }

// SetWriteDeadline sets the write deadline, from any goroutine, as net.Conn
// promises: it applies to the next write, and also to one in progress, which
// it reaches through the connection underneath.
func (c *Conn) SetWriteDeadline(t time.Time) error {
	c.wdl.Store(&t)
	return c.ws.NetConn().SetWriteDeadline(t)
}

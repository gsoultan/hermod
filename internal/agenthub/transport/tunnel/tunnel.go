// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

// Package tunnel is Hermod's end of hermod-agent's WebSocket tunnel: an HTTP
// handler that accepts the WebSocket on the API server's port, and a
// net.Listener that hands each one to the gRPC server as if it had arrived on
// the gRPC port. An agent behind Cloudflare Tunnel, or any proxy that passes
// HTTP but not gRPC, reaches the same AgentService this way.
package tunnel

import (
	"net"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	wire "github.com/gsoultan/hermod/pkg/agent/tunnel"
)

// DefaultMaxTunnels bounds the tunnels open at once. Each is a connection
// the gRPC server serves, and the upgrade is reachable without a token (the
// token is checked inside, by AgentService), so it is bounded like any other
// unauthenticated door.
const DefaultMaxTunnels = 1024

// handoff is how long the handler waits for the gRPC server to take a
// tunnel. It must stay short: the handler runs inside middleware that holds
// a lock for the length of the request.
const handoff = 5 * time.Second

// Listener accepts tunnels over HTTP and serves them as connections.
type Listener struct {
	conns chan net.Conn
	done  chan struct{}
	once  sync.Once
	slots chan struct{}
	up    websocket.Upgrader
}

var (
	_ net.Listener = (*Listener)(nil)
	_ http.Handler = (*Listener)(nil)
)

// NewListener returns a listener admitting at most limit tunnels at once;
// limit <= 0 means DefaultMaxTunnels.
func NewListener(limit int) *Listener {
	if limit <= 0 {
		limit = DefaultMaxTunnels
	}
	l := &Listener{
		conns: make(chan net.Conn),
		done:  make(chan struct{}),
		slots: make(chan struct{}, limit),
	}
	l.up = websocket.Upgrader{
		ReadBufferSize:   16 << 10,
		WriteBufferSize:  16 << 10,
		HandshakeTimeout: 10 * time.Second,
		Subprotocols:     []string{wire.Subprotocol},
		// hermod-agent sends no Origin. A browser always does, and a page
		// has no business opening this tunnel with its user's cookies.
		CheckOrigin: func(r *http.Request) bool { return r.Header.Get("Origin") == "" },
	}
	return l
}

// ServeHTTP upgrades an agent's request and hands the tunnel to Accept. It
// returns as soon as the gRPC server has it: the connection lives on after
// the request.
func (l *Listener) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Header.Get("Origin") != "":
		http.Error(w, "browsers may not open the agent tunnel", http.StatusForbidden)
		return
	case !websocket.IsWebSocketUpgrade(r) || !slices.Contains(websocket.Subprotocols(r), wire.Subprotocol):
		http.Error(w, "this is hermod-agent's tunnel: run hermod-agent with -server wss://"+r.Host, http.StatusBadRequest)
		return
	}
	if l.closed() {
		http.Error(w, "agent service is not running", http.StatusServiceUnavailable)
		return
	}
	select {
	case l.slots <- struct{}{}:
	default:
		http.Error(w, "too many agent tunnels", http.StatusServiceUnavailable)
		return
	}
	ws, err := l.up.Upgrade(w, r, nil)
	if err != nil {
		<-l.slots // Upgrade has already answered the request
		return
	}
	c := &conn{Conn: wire.New(ws), release: func() { <-l.slots }}
	t := time.NewTimer(handoff)
	defer t.Stop()
	select {
	case l.conns <- c:
	case <-l.done:
		_ = c.Close()
	case <-t.C:
		_ = c.Close()
	}
}

func (l *Listener) closed() bool {
	select {
	case <-l.done:
		return true
	default:
		return false
	}
}

// Accept waits for the next tunnel.
func (l *Listener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

// Close stops accepting tunnels. Open ones are the gRPC server's to close.
func (l *Listener) Close() error {
	l.once.Do(func() { close(l.done) })
	return nil
}

// Addr names the tunnel's path.
func (l *Listener) Addr() net.Addr { return addr{} }

type addr struct{}

func (addr) Network() string { return "websocket" }
func (addr) String() string  { return wire.Path }

// conn gives its slot back when it is closed, once.
type conn struct {
	*wire.Conn
	release func()
	once    sync.Once
}

func (c *conn) Close() error {
	err := c.Conn.Close()
	c.once.Do(c.release)
	return err
}

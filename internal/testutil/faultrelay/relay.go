// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

// Package faultrelay is a TCP relay for tests that break the network between
// a client and a database on purpose.
//
// It can freeze the connections it carries, which is how a partition looks
// from both ends: nothing arrives and nothing is closed, so no read or write
// fails by itself. It can refuse every connection, as an unreachable server
// does, and it can send new connections to another server, as a failover
// behind one address does.
package faultrelay

import (
	"context"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type pair struct {
	conns  [2]net.Conn
	frozen atomic.Bool
}

// Relay forwards every connection made to Addr to its target.
type Relay struct {
	ln     net.Listener
	refuse atomic.Bool
	mu     sync.Mutex
	target string
	pairs  []*pair
}

// New starts a relay to target ("host:port") that stops with the test.
func New(t testing.TB, target string) *Relay {
	t.Helper()
	ln, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	r := &Relay{ln: ln, target: target}
	go r.serve()
	t.Cleanup(r.close)
	return r
}

// Addr is the address clients connect to.
func (r *Relay) Addr() string { return r.ln.Addr().String() }

func (r *Relay) serve() {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	for {
		c, err := r.ln.Accept()
		if err != nil {
			return
		}
		if r.refuse.Load() {
			_ = c.Close()
			continue
		}
		r.mu.Lock()
		target := r.target
		r.mu.Unlock()
		up, err := dialer.DialContext(context.Background(), "tcp", target)
		if err != nil {
			_ = c.Close()
			continue
		}
		p := &pair{conns: [2]net.Conn{c, up}}
		r.mu.Lock()
		r.pairs = append(r.pairs, p)
		r.mu.Unlock()
		go pipe(p, c, up)
		go pipe(p, up, c)
	}
}

// pipe copies src to dst. A frozen pair holds what it read and never closes.
func pipe(p *pair, dst, src net.Conn) {
	buf := make([]byte, 32<<10)
	for {
		n, err := src.Read(buf)
		for p.frozen.Load() {
			time.Sleep(20 * time.Millisecond)
		}
		if n > 0 {
			if _, werr := dst.Write(buf[:n]); werr != nil {
				_ = src.Close()
				return
			}
		}
		if err != nil {
			_ = dst.Close()
			return
		}
	}
}

// Partition freezes every connection open now, for good. Later connections
// go through.
func (r *Relay) Partition() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, p := range r.pairs {
		p.frozen.Store(true)
	}
	r.pairs = nil
}

// Cut closes every connection open now, with a reset.
func (r *Relay) Cut() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cutLocked()
}

func (r *Relay) cutLocked() {
	for _, p := range r.pairs {
		for _, c := range p.conns {
			if tc, ok := c.(*net.TCPConn); ok {
				_ = tc.SetLinger(0)
			}
			_ = c.Close()
		}
	}
	r.pairs = nil
}

// RefuseAll cuts what is open and refuses every new connection.
func (r *Relay) RefuseAll() {
	r.refuse.Store(true)
	r.Cut()
}

// Accept lets connections through again after RefuseAll.
func (r *Relay) Accept() { r.refuse.Store(false) }

// Retarget cuts what is open and sends new connections to target.
func (r *Relay) Retarget(target string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.target = target
	r.cutLocked()
}

func (r *Relay) close() {
	_ = r.ln.Close()
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, p := range r.pairs {
		p.frozen.Store(false)
	}
	r.cutLocked()
}

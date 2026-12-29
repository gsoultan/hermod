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

package registry

import (
	"io"
	"net"
	"net/url"
	"os"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/storage"
)

// --- "connection reset by peer" on a DB Lookup behind PgBouncer ---------------
//
// Reported Dec 2026. Something between Hermod and PgBouncer (a firewall, NAT
// or PgBouncer itself) drops a connection without telling Hermod. The pooled
// connection still looks healthy, and the reset arrives as the answer to the
// next lookup's query. This stands a proxy in for that something: once cut,
// it answers the next bytes on every connection it had with a reset.
//
//	PGBOUNCER_DSN='postgres://postgres@127.0.0.1:6432/postgres?sslmode=disable' \
//	go test -tags integration -run TestLookupSurvivesADroppedPoolerConnection ./internal/engine/registry/
func TestLookupSurvivesADroppedPoolerConnection(t *testing.T) {
	dsn := os.Getenv("PGBOUNCER_DSN")
	if dsn == "" {
		t.Skip("integration: set PGBOUNCER_DSN to run")
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	p := newCuttingProxy(t, u.Host)
	u.Host = p.addr()
	r := proofRegistry(t, map[string]string{"pgb": u.String()})
	node := func() *storage.WorkflowNode {
		n := lookupNode("pgb", `SELECT 'open' AS status, {{.code}}::text AS code`)
		n.Config["ttl"] = "0"
		n.Config["timeout"] = "10s"
		return n
	}

	// Several lookups at once, so the pool keeps several idle connections.
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if err := runNode(t.Context(), r, "wf-cut", node()); err != nil {
				t.Errorf("lookup before the cut: %v", err)
			}
		})
	}
	wg.Wait()

	p.cut()
	for range 8 {
		wg.Go(func() {
			if err := runNode(t.Context(), r, "wf-cut", node()); err != nil {
				t.Errorf("lookup after the cut: %v", err)
			}
		})
	}
	wg.Wait()
	if p.resets.Load() == 0 {
		t.Error("no connection was reset, so this proved nothing")
	}

	p.cut()
	p.refuse()
	err = runNode(t.Context(), r, "wf-cut", node())
	t.Logf("error: %v", err)
	wantAll(t, err, "the connection to the database was cut", "Check that the database")
	if d := hermod.DiagnosisOf(err); d == nil || d.Kind != "connection_lost" {
		t.Errorf("diagnosis = %+v, want a lost connection", d)
	}
}

// cuttingProxy forwards to a server until it is cut, then resets every
// connection it had the next time its client sends something on it.
type cuttingProxy struct {
	ln     net.Listener
	target string
	epoch  atomic.Int32
	resets atomic.Int32
}

func newCuttingProxy(t *testing.T, target string) *cuttingProxy {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &cuttingProxy{ln: ln, target: target}
	t.Cleanup(p.refuse)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go p.serve(c.(*net.TCPConn), p.epoch.Load())
		}
	}()
	return p
}

func (p *cuttingProxy) addr() string { return p.ln.Addr().String() }
func (p *cuttingProxy) cut()         { p.epoch.Add(1) }
func (p *cuttingProxy) refuse()      { _ = p.ln.Close() }

func (p *cuttingProxy) serve(client *net.TCPConn, epoch int32) {
	server, err := net.Dial("tcp", p.target)
	if err != nil {
		_ = client.Close()
		return
	}
	defer func() { _ = server.Close() }()
	go func() { _, _ = io.Copy(client, server) }()
	buf := make([]byte, 32<<10)
	for {
		n, err := client.Read(buf)
		if err != nil {
			_ = client.Close()
			return
		}
		if p.epoch.Load() != epoch {
			p.resets.Add(1)
			_ = client.SetLinger(0) // close with a RST
			_ = client.Close()
			return
		}
		if _, err := server.Write(buf[:n]); err != nil {
			_ = client.Close()
			return
		}
	}
}

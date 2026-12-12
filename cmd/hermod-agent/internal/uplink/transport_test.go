// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package uplink

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc"

	agenttunnel "github.com/gsoultan/hermod/internal/agenthub/transport/tunnel"
	pb "github.com/gsoultan/hermod/pkg/agent/proto"
)

// startTunnelServer serves f behind Hermod's real tunnel handler, as the
// HTTP port does, and returns the HTTP server. inspect, when set, sees each
// request first.
func startTunnelServer(t *testing.T, f *fakeServer, inspect func(*http.Request)) *httptest.Server {
	t.Helper()
	ln := agenttunnel.NewListener(0)
	srv := grpc.NewServer()
	pb.RegisterAgentServiceServer(srv, f)
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(srv.Stop)
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if inspect != nil {
			inspect(r)
		}
		if r.URL.Path != "/api/agent-tunnel" {
			http.NotFound(w, r)
			return
		}
		ln.ServeHTTP(w, r)
	}))
	t.Cleanup(hs.Close)
	return hs
}

func tunnelConfig(t *testing.T, server string, opt TransportOptions) Config {
	t.Helper()
	tr, err := NewTransport(server, opt)
	if err != nil {
		t.Fatal(err)
	}
	cfg := baseConfig(tr.Dialer, openSpool(t))
	cfg.Address, cfg.Authority, cfg.Creds = tr.Target, tr.Authority, tr.Creds
	return cfg
}

// Cloudflare Tunnel's public hostnames, and many reverse and corporate
// proxies, carry HTTP and WebSockets but not gRPC. The agent's stream runs
// inside a WebSocket to Hermod's HTTP port instead, unchanged: records go,
// acknowledgements come back, the token travels inside.
func TestDeliversRecordsThroughTheWebSocketTunnel(t *testing.T) {
	f := newFake()
	var cfAccess atomic.Value
	hs := startTunnelServer(t, f, func(r *http.Request) {
		if r.URL.Path == "/api/agent-tunnel" {
			cfAccess.Store(r.Header.Get("CF-Access-Client-Id") + "/" + r.Header.Get("CF-Access-Client-Secret"))
		}
	})
	header := http.Header{}
	header.Set("CF-Access-Client-Id", "id.access")
	header.Set("CF-Access-Client-Secret", "s3cret")
	cfg := tunnelConfig(t, "ws"+strings.TrimPrefix(hs.URL, "http"), TransportOptions{Header: header})
	appendN(t, cfg.Spool, 300)
	runUntilTestEnds(t, cfg)
	f.waitFor(t, func() bool { return len(f.received) >= 300 && cfg.Spool.Stats().Waiting == 0 })
	if got := cfAccess.Load(); got != "id.access/s3cret" {
		t.Fatalf("Access headers at the server = %v", got)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.tokens) == 0 || f.tokens[0] != "Bearer secret-token" {
		t.Fatalf("token at the server = %v", f.tokens)
	}
}

// From a private network the way out is often an HTTP proxy. The tunnel
// goes through it with CONNECT, as any HTTPS client's would.
func TestTheTunnelGoesThroughAnHTTPProxy(t *testing.T) {
	f := newFake()
	hs := startTunnelServer(t, f, nil)
	var proxied atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect {
			http.Error(w, "CONNECT only", http.StatusMethodNotAllowed)
			return
		}
		proxied.Add(1)
		var d net.Dialer
		upstream, err := d.DialContext(r.Context(), "tcp", r.Host)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		hj, _ := w.(http.Hijacker)
		client, rw, err := hj.Hijack()
		if err != nil {
			_ = upstream.Close()
			return
		}
		_, _ = client.Write([]byte("HTTP/1.1 200 Connection established\r\n\r\n"))
		go func() { _, _ = io.Copy(upstream, rw); _ = upstream.Close() }()
		go func() { _, _ = io.Copy(client, bufio.NewReader(upstream)); _ = client.Close() }()
	}))
	t.Cleanup(proxy.Close)
	pu, _ := url.Parse(proxy.URL)
	cfg := tunnelConfig(t, "ws"+strings.TrimPrefix(hs.URL, "http"), TransportOptions{
		Proxy: func(*http.Request) (*url.URL, error) { return pu, nil },
	})
	appendN(t, cfg.Spool, 10)
	runUntilTestEnds(t, cfg)
	f.waitFor(t, func() bool { return len(f.received) >= 10 })
	if proxied.Load() == 0 {
		t.Fatal("the tunnel did not go through the proxy")
	}
}

func TestTransportReadsTheServerAddress(t *testing.T) {
	cases := []struct {
		server  string
		target  string
		tunnel  bool
		wantErr string
		plain   bool
	}{
		{server: "hermod.example.com:9090", target: "hermod.example.com:9090"},
		{server: "wss://hermod.example.com", target: "passthrough:///hermod.example.com", tunnel: true},
		{server: "https://hermod.example.com:8443/", target: "passthrough:///hermod.example.com:8443", tunnel: true},
		{server: "wss://hermod.example.com/hermod/api/agent-tunnel", target: "passthrough:///hermod.example.com", tunnel: true},
		{server: "ws://127.0.0.1:4000", target: "passthrough:///127.0.0.1:4000", tunnel: true},
		{server: "ws://hermod.example.com", wantErr: "only localhost"},
		{server: "http://hermod.example.com", wantErr: "only localhost"},
		{server: "wss://user:pw@hermod.example.com", wantErr: "no user"},
		{server: "ftp://hermod.example.com", wantErr: "use host:port"},
		{server: "wss://hermod.example.com", plain: true, wantErr: "-plaintext"},
	}
	for _, c := range cases {
		tr, err := NewTransport(c.server, TransportOptions{Plaintext: c.plain})
		if c.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("%s: err = %v, want %q", c.server, err, c.wantErr)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", c.server, err)
			continue
		}
		if tr.Target != c.target || tr.Tunnel != c.tunnel || (c.tunnel && tr.Dialer == nil) {
			t.Errorf("%s: target %q tunnel %v; want %q %v", c.server, tr.Target, tr.Tunnel, c.target, c.tunnel)
		}
	}
}

// Behind Cloudflare Access without a service token the upgrade is answered
// with a redirect to a login page. The error must say so, not just "bad
// handshake".
func TestTunnelErrorsSayWhatAnswered(t *testing.T) {
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://team.cloudflareaccess.com/login", http.StatusFound)
	}))
	t.Cleanup(hs.Close)
	tr, err := NewTransport("ws"+strings.TrimPrefix(hs.URL, "http"), TransportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	_, err = tr.Dialer(ctx, "")
	if err == nil || !strings.Contains(err.Error(), "302") || !strings.Contains(err.Error(), "service token") {
		t.Fatalf("err = %v; want the status and the Access hint", err)
	}
}

// A server, or a proxy in front of it, that takes the stream and never
// answers used to hold the agent in the handshake for ever: no records sent,
// no reconnect. The handshake is bounded.
func TestAServerThatNeverWelcomesIsLeft(t *testing.T) {
	f := newFake()
	f.silent = true
	dial := startFake(t, f)
	cfg := baseConfig(dial, openSpool(t))
	cfg.HandshakeTimeout = 100 * time.Millisecond
	states := make(chan error, 10)
	cfg.OnState = func(connected bool, err error) {
		if !connected {
			select {
			case states <- err:
			default:
			}
		}
	}
	runUntilTestEnds(t, cfg)
	select {
	case err := <-states:
		if err == nil || !strings.Contains(err.Error(), "no welcome") {
			t.Fatalf("err = %v; want the handshake timeout", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the agent is still waiting for a welcome")
	}
}

func TestJitterStaysInTheUpperHalf(t *testing.T) {
	for range 1000 {
		if d := jitter(10 * time.Second); d < 5*time.Second || d > 10*time.Second {
			t.Fatalf("jitter(10s) = %s", d)
		}
	}
}

// Ending the agent's stream leaves nothing running behind it: not the
// session's goroutines, not gRPC's, not the tunnel's, across reconnects.
func TestRunLeavesNoGoroutinesBehind(t *testing.T) {
	f := newFake()
	f.dropAfter = 5 // one reconnect on the way
	hs := startTunnelServer(t, f, nil)
	before := runtime.NumGoroutine()
	cfg := tunnelConfig(t, "ws"+strings.TrimPrefix(hs.URL, "http"), TransportOptions{})
	appendN(t, cfg.Spool, 20)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); _ = Run(ctx, cfg) }()
	f.waitFor(t, func() bool { return cfg.Spool.Stats().Waiting == 0 })
	cancel()
	<-done
	deadline := time.Now().Add(5 * time.Second)
	for runtime.NumGoroutine() > before {
		if time.Now().After(deadline) {
			buf := make([]byte, 1<<16)
			t.Fatalf("%d goroutines before, %d after:\n%s", before, runtime.NumGoroutine(), buf[:runtime.Stack(buf, true)])
		}
		time.Sleep(10 * time.Millisecond)
	}
}

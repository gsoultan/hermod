// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package browser

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"time"
)

// gate is the only way out of a browser Hermod starts: a proxy on the
// loopback interface that connects to listed hosts and refuses the rest. It
// stands behind the request interception in session.go, and covers what that
// cannot see: WebSockets, and whatever the browser fetches for itself.
type gate struct {
	hosts Hosts
	ln    net.Listener
	srv   *http.Server
	dial  net.Dialer
}

const gateDialTimeout = 15 * time.Second

func newGate(hosts Hosts) (*gate, error) {
	var lc net.ListenConfig
	ln, err := lc.Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	g := &gate{hosts: hosts, ln: ln, dial: net.Dialer{Timeout: gateDialTimeout}}
	g.srv = &http.Server{Handler: g, ReadHeaderTimeout: gateDialTimeout}
	go func() { _ = g.srv.Serve(ln) }()
	return g, nil
}

func (g *gate) addr() string { return g.ln.Addr().String() }

// close stops the proxy. Tunnels are hijacked connections, which Close does
// not end; each ends when the browser, which is stopped first, goes away.
func (g *gate) close() { _ = g.srv.Close() }

// ServeHTTP implements http.Handler.
func (g *gate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodConnect {
		g.tunnel(w, r)
		return
	}
	port := r.URL.Port()
	if port == "" {
		port = "80"
	}
	if r.URL.Scheme != "http" || !g.hosts.Allows(r.URL.Hostname(), port) {
		http.Error(w, "not a listed website", http.StatusForbidden)
		return
	}
	proxy := &httputil.ReverseProxy{
		Rewrite:       func(pr *httputil.ProxyRequest) { pr.Out.Host = pr.In.Host },
		Transport:     &http.Transport{DialContext: g.dial.DialContext, DisableKeepAlives: true},
		FlushInterval: -1,
	}
	proxy.ServeHTTP(w, r)
}

func (g *gate) tunnel(w http.ResponseWriter, r *http.Request) {
	host, port, err := net.SplitHostPort(r.Host)
	if err != nil || !g.hosts.Allows(host, port) {
		http.Error(w, "not a listed website", http.StatusForbidden)
		return
	}
	up, err := g.dial.DialContext(r.Context(), "tcp", net.JoinHostPort(host, port))
	if err != nil {
		http.Error(w, "could not connect", http.StatusBadGateway)
		return
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		_ = up.Close()
		http.Error(w, "cannot tunnel", http.StatusInternalServerError)
		return
	}
	down, buf, err := hj.Hijack()
	if err != nil {
		_ = up.Close()
		return
	}
	if _, err := io.WriteString(down, "HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
		_ = up.Close()
		_ = down.Close()
		return
	}
	// Each side's end closes both, so neither copy outlives the other.
	go func() {
		defer func() { _ = up.Close() }()
		defer func() { _ = down.Close() }()
		_, _ = io.Copy(up, buf)
	}()
	defer func() { _ = up.Close() }()
	defer func() { _ = down.Close() }()
	_, _ = io.Copy(down, up)
}

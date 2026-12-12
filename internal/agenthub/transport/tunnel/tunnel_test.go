// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package tunnel

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	wire "github.com/gsoultan/hermod/pkg/agent/tunnel"
)

// dial opens a tunnel and reports the status the server answered with.
func dial(t *testing.T, hs *httptest.Server, header http.Header, protos ...string) (*websocket.Conn, int, error) {
	t.Helper()
	d := websocket.Dialer{Subprotocols: protos, HandshakeTimeout: 5 * time.Second}
	ws, resp, err := d.DialContext(t.Context(), "ws"+strings.TrimPrefix(hs.URL, "http"), header)
	code := 0
	if resp != nil {
		code = resp.StatusCode
		_ = resp.Body.Close()
	}
	return ws, code, err
}

func serve(t *testing.T, l *Listener) *httptest.Server {
	t.Helper()
	hs := httptest.NewServer(l)
	t.Cleanup(hs.Close)
	t.Cleanup(func() { _ = l.Close() })
	return hs
}

// The tunnel's bytes reach whatever accepts from the listener, both ways.
func TestTunnelCarriesBytesBothWays(t *testing.T) {
	l := NewListener(0)
	hs := serve(t, l)
	got := make(chan string, 1)
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		buf := make([]byte, 5)
		_, _ = io.ReadFull(c, buf)
		_, _ = c.Write([]byte("pong!"))
		got <- string(buf)
	}()
	ws, _, err := dial(t, hs, nil, wire.Subprotocol)
	if err != nil {
		t.Fatal(err)
	}
	c := wire.New(ws)
	defer c.Close()
	// Split across messages: the reader must join them into one stream.
	_, _ = c.Write([]byte("pi"))
	_, _ = c.Write([]byte("ng!"))
	buf := make([]byte, 5)
	if _, err := io.ReadFull(c, buf); err != nil || string(buf) != "pong!" {
		t.Fatalf("read %q, %v", buf, err)
	}
	if s := <-got; s != "ping!" {
		t.Fatalf("server read %q", s)
	}
}

// A browser page must not be able to open the tunnel with its user's
// cookies, and nothing but an agent should land on the gRPC server.
func TestTunnelRefusesBrowsersAndStrangers(t *testing.T) {
	hs := serve(t, NewListener(0))
	h := http.Header{}
	h.Set("Origin", "https://evil.example")
	if _, code, err := dial(t, hs, h, wire.Subprotocol); err == nil || code != http.StatusForbidden {
		t.Fatalf("with an Origin: err %v status %v; want 403", err, code)
	}
	if _, code, err := dial(t, hs, nil, "chat"); err == nil || code != http.StatusBadRequest {
		t.Fatalf("without the subprotocol: err %v status %v; want 400", err, code)
	}
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, hs.URL, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("plain GET: status %d; want 400", resp.StatusCode)
	}
}

// The upgrade is reachable without a token, so open tunnels are bounded, and
// a closed one gives its place back.
func TestTunnelBoundsOpenTunnels(t *testing.T) {
	l := NewListener(1)
	hs := serve(t, l)
	accepted := make(chan interface{ Close() error }, 2)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			accepted <- c
		}
	}()
	ws, _, err := dial(t, hs, nil, wire.Subprotocol)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	first := <-accepted
	if _, code, err := dial(t, hs, nil, wire.Subprotocol); err == nil || code != http.StatusServiceUnavailable {
		t.Fatalf("second tunnel: err %v status %v; want 503", err, code)
	}
	_ = first.Close()
	_ = first.Close() // twice gives back one place, not two
	ws2, _, err := dial(t, hs, nil, wire.Subprotocol)
	if err != nil {
		t.Fatalf("after the first closed: %v", err)
	}
	defer ws2.Close()
	<-accepted
	if _, code, err := dial(t, hs, nil, wire.Subprotocol); err == nil || code != http.StatusServiceUnavailable {
		t.Fatalf("third tunnel: err %v status %v; want 503", err, code)
	}
}

// Closed, the listener stops Accept and refuses new tunnels.
func TestClosedListenerRefuses(t *testing.T) {
	l := NewListener(0)
	hs := serve(t, l)
	_ = l.Close()
	if _, err := l.Accept(); err == nil {
		t.Fatal("Accept after Close returned no error")
	}
	if _, code, err := dial(t, hs, nil, wire.Subprotocol); err == nil || code != http.StatusServiceUnavailable {
		t.Fatalf("after Close: err %v status %v; want 503", err, code)
	}
}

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
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

// The gate is what stops a browser from reaching a website nobody listed when
// the request interception cannot see the connection.
func TestGateConnectsOnlyToListedHosts(t *testing.T) {
	t.Parallel()
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, "hello from %s", r.Host)
	}))
	t.Cleanup(site.Close)
	listed := site.Listener.Addr().String()
	hosts, err := ParseHosts([]string{listed})
	if err != nil {
		t.Fatal(err)
	}
	g, err := newGate(hosts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(g.close)
	_, port, _ := net.SplitHostPort(listed)

	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(&url.URL{Scheme: "http", Host: g.addr()})}}
	for _, tc := range []struct {
		name, host string
		want       int
	}{
		{"the listed website", listed, http.StatusOK},
		{"its server by another name", "other.invalid:" + port, http.StatusForbidden},
		{"another port on it", "127.0.0.1:1", http.StatusForbidden},
		{"the address of cloud credentials", "169.254.169.254", http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+tc.host+"/", http.NoBody)
			if err != nil {
				t.Fatal(err)
			}
			resp, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = resp.Body.Close() }()
			if resp.StatusCode != tc.want {
				t.Errorf("status = %d, want %d", resp.StatusCode, tc.want)
			}
			if got := tunnelStatus(t, g.addr(), tc.host); got != tc.want {
				t.Errorf("tunnel status = %d, want %d", got, tc.want)
			}
		})
	}
}

// tunnelStatus asks the gate for a tunnel, as a browser does for https and
// for WebSockets, and uses it when it opens.
func tunnelStatus(t *testing.T, gate, host string) int {
	t.Helper()
	if _, _, err := net.SplitHostPort(host); err != nil {
		host += ":443"
	}
	var d net.Dialer
	conn, err := d.DialContext(t.Context(), "tcp", gate)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_, _ = fmt.Fprintf(conn, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", host, host)
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode
	}
	_, _ = fmt.Fprintf(conn, "GET / HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", host)
	inner, err := http.ReadResponse(br, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer inner.Body.Close()
	if body, _ := io.ReadAll(inner.Body); string(body) != "hello from "+host {
		t.Errorf("through the tunnel: %q", body)
	}
	return resp.StatusCode
}

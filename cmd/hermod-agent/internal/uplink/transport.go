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
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/gsoultan/hermod/pkg/agent/tunnel"
)

// Transport is how the agent reaches Hermod: the gRPC target, its
// credentials, and the dialer that opens the connection under it.
type Transport struct {
	// Target is what gRPC dials.
	Target string
	// Authority is the :authority gRPC sends; empty means Target's host.
	Authority string
	Creds     credentials.TransportCredentials
	// Dialer opens the connection gRPC runs on. Nil is gRPC's own, which
	// goes through $HTTPS_PROXY (and honours $NO_PROXY) when it is set.
	Dialer func(ctx context.Context, addr string) (net.Conn, error)
	// Tunnel is true when the stream runs inside a WebSocket.
	Tunnel bool
}

// TransportOptions are what the operator chose besides the server.
type TransportOptions struct {
	CAFile    string
	Plaintext bool
	// Header is sent with the tunnel's WebSocket upgrade, such as a
	// Cloudflare Access service token. It does not apply to plain gRPC.
	Header http.Header
	// Proxy picks the tunnel's HTTP proxy; nil is $HTTPS_PROXY, $HTTP_PROXY
	// and $NO_PROXY, as for any HTTP client.
	Proxy func(*http.Request) (*url.URL, error)
}

// tunnelHandshake bounds the WebSocket upgrade, proxy included. A slow link
// gets the whole of it; an address that swallows packets does not hold the
// agent for ever.
const tunnelHandshake = 30 * time.Second

// NewTransport works out how to reach server:
//
//   - host:port is gRPC straight to Hermod's gRPC port, over TLS.
//   - wss://host[:port][/path] (or https://) runs the same gRPC stream inside
//     a WebSocket to Hermod's HTTP port, for networks that pass only HTTP:
//     a Cloudflare Tunnel public hostname, a reverse proxy, a corporate
//     proxy. The path defaults to /api/agent-tunnel.
//
// ws:// and http://, like -plaintext, are allowed only to this machine.
func NewTransport(server string, opt TransportOptions) (Transport, error) {
	if !strings.Contains(server, "://") {
		creds, err := TransportCredentials(server, opt.CAFile, opt.Plaintext)
		if err != nil {
			return Transport{}, err
		}
		return Transport{Target: server, Creds: creds}, nil
	}
	u, err := tunnelURL(server, opt.Plaintext)
	if err != nil {
		return Transport{}, err
	}
	var tlsCfg *tls.Config
	if u.Scheme == "wss" {
		if tlsCfg, err = tlsConfig(u.Hostname(), opt.CAFile); err != nil {
			return Transport{}, err
		}
	}
	proxy := opt.Proxy
	if proxy == nil {
		proxy = http.ProxyFromEnvironment
	}
	d := &websocket.Dialer{
		Proxy:            proxy,
		TLSClientConfig:  tlsCfg,
		HandshakeTimeout: tunnelHandshake,
		ReadBufferSize:   16 << 10,
		WriteBufferSize:  16 << 10,
		Subprotocols:     []string{tunnel.Subprotocol},
	}
	header := opt.Header.Clone()
	if header == nil {
		header = http.Header{}
	}
	endpoint := u.String()
	return Transport{
		// passthrough: the WebSocket dialer resolves the host, and through
		// a proxy the proxy does.
		Target:    "passthrough:///" + u.Host,
		Authority: u.Host,
		// TLS is the WebSocket's; the gRPC inside it is plain.
		Creds:  insecure.NewCredentials(),
		Tunnel: true,
		Dialer: func(ctx context.Context, _ string) (net.Conn, error) {
			ws, resp, err := d.DialContext(ctx, endpoint, header)
			if err != nil {
				return nil, tunnelError(endpoint, resp, err)
			}
			if resp != nil && resp.Body != nil {
				_ = resp.Body.Close()
			}
			return tunnel.New(ws), nil
		},
	}, nil
}

// tunnelURL checks the -server URL and fills in the tunnel's path.
func tunnelURL(server string, plaintext bool) (*url.URL, error) {
	u, err := url.Parse(server)
	if err != nil {
		return nil, fmt.Errorf("server %q: %w", server, err)
	}
	switch u.Scheme {
	case "https":
		u.Scheme = "wss"
	case "http":
		u.Scheme = "ws"
	case "wss", "ws":
	default:
		return nil, fmt.Errorf("server %q: use host:port for gRPC, or wss://host for the WebSocket tunnel", server)
	}
	if u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("server %q: want wss://host[:port][/path], with no user, query or fragment", server)
	}
	if u.Scheme == "ws" && !isLoopback(u.Hostname()) {
		return nil, fmt.Errorf("refusing %s://%s: only localhost may be reached without TLS; use wss://", u.Scheme, u.Host)
	}
	if u.Scheme == "wss" && plaintext {
		return nil, errors.New("-plaintext does not apply to wss://; use ws:// for a local test server")
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = tunnel.Path
	}
	return u, nil
}

// tunnelError says what answered, when something did: behind Cloudflare
// Access a missing service token is a redirect to a login page, and a
// proxy that refuses is a 403, neither of which a bare "bad handshake" says.
func tunnelError(endpoint string, resp *http.Response, err error) error {
	if resp == nil {
		return fmt.Errorf("tunnel %s: %w", endpoint, err)
	}
	defer func() { _ = resp.Body.Close() }()
	hint := ""
	switch {
	case resp.StatusCode >= 300 && resp.StatusCode < 400, resp.StatusCode == http.StatusForbidden && resp.Header.Get("Cf-Ray") != "":
		hint = " (behind Cloudflare Access? give the agent a service token: -cf-access-client-id and $HERMOD_AGENT_CF_ACCESS_CLIENT_SECRET)"
	case resp.StatusCode == http.StatusNotFound:
		hint = " (is this Hermod's HTTP address, and is Hermod new enough to accept the tunnel?)"
	}
	return fmt.Errorf("tunnel %s: server answered %s%s", endpoint, resp.Status, hint)
}

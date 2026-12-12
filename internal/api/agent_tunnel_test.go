// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/encoding/gzip"
	"google.golang.org/grpc/metadata"

	"github.com/gsoultan/hermod/internal/engine/registry"
	infrahttp "github.com/gsoultan/hermod/internal/infra/transport/http"
	"github.com/gsoultan/hermod/internal/storage"
	agentpb "github.com/gsoultan/hermod/pkg/agent/proto"
	agentwire "github.com/gsoultan/hermod/pkg/agent/tunnel"
)

// An agent that can reach Hermod only over HTTP — through a Cloudflare
// Tunnel public hostname, which does not carry gRPC, or a proxy — opens a
// WebSocket on the HTTP port and runs its gRPC stream inside. This drives it
// through the handler the process really serves, middleware and all, into
// the gRPC server the process really builds, with the token checked there
// and messages gzipped as an agent on a slow link sends them.
func TestAnAgentConnectsThroughTheHTTPTunnel(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HERMOD_CONFIG_DIR", dir)
	srv := NewServer(registry.NewRegistry(nil), nil, nil, filepath.Join(dir, "config.yaml"), nil)
	t.Cleanup(srv.Stop)
	grpcSrv := srv.newGRPCServer()
	go func() { _ = grpcSrv.Serve(srv.tunnel()) }()
	t.Cleanup(grpcSrv.Stop)
	hs := httptest.NewServer(srv.Routes())
	t.Cleanup(hs.Close)

	body, _ := json.Marshal(map[string]any{
		"db": map[string]string{"type": "sqlite", "conn": filepath.Join(dir, "hermod.db"),
			"crypto_master_key": "0123456789abcdef0123456789abcdef"},
		"admin": map[string]string{"username": "admin", "password": "admin-password", "email": "admin@example.com"},
	})
	rec := httptest.NewRecorder()
	infrahttp.NewInfraHandler(srv.Handler).FinalizeInitialSetup(rec,
		httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/config/setup", bytes.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("setup returned %d: %s", rec.Code, rec.Body)
	}
	token, hash, err := storage.NewAgentToken("agt-tunnel")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if err := srv.Handler.Storage.(storage.AgentStore).CreateAgent(ctx, storage.Agent{ID: "agt-tunnel", VHost: "default", Name: "pi", TokenHash: hash}); err != nil {
		t.Fatal(err)
	}

	endpoint := "ws" + strings.TrimPrefix(hs.URL, "http") + agentwire.Path
	dialer := websocket.Dialer{Subprotocols: []string{agentwire.Subprotocol}}
	conn, err := grpc.NewClient("passthrough:///hermod",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			ws, resp, err := dialer.DialContext(ctx, endpoint, nil)
			if resp != nil && resp.Body != nil {
				_ = resp.Body.Close()
			}
			if err != nil {
				return nil, err
			}
			return agentwire.New(ws), nil
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(grpc.UseCompressor(gzip.Name)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	cctx := metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+token)
	st, err := agentpb.NewAgentServiceClient(conn).Connect(cctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Send(&agentpb.ConnectRequest{Body: &agentpb.ConnectRequest_Hello{Hello: &agentpb.Hello{Version: "test"}}}); err != nil {
		t.Fatal(err)
	}
	first, err := st.Recv()
	if err != nil || first.GetWelcome().GetAgentId() != "agt-tunnel" {
		t.Fatalf("connect through the tunnel = %v, %v; want a Welcome", first, err)
	}
}

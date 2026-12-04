// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package discord

import (
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// An empty poll called Read again from inside Read, below a deferred
// resp.Body.Close. Every poll of a quiet channel added a stack frame that was
// only given back when a message finally arrived: a channel quiet for a day,
// polled every second, held tens of thousands of frames.
func TestQuietChannelDoesNotDeepenTheStack(t *testing.T) {
	var polls, conns, depth atomic.Int32
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := polls.Add(1)
		if n == 30 {
			buf := make([]byte, 1<<20)
			depth.Store(int32(strings.Count(string(buf[:runtime.Stack(buf, true)]), "(*DiscordSource).Read(")))
		}
		if n <= 30 {
			_, _ = w.Write([]byte(`[]`))
			return
		}
		_, _ = w.Write([]byte(`[{"id": "123", "content": "hello", "author": {"id": "u1"}}]`))
	}))
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			conns.Add(1)
		}
	}
	server.Start()
	defer server.Close()

	s := NewDiscordSource("token", "chan", time.Millisecond)
	s.baseURL = server.URL
	msg, err := s.Read(t.Context())
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if msg.ID() != "123" {
		t.Errorf("id = %q", msg.ID())
	}
	if d := depth.Load(); d > 2 {
		t.Errorf("after 29 empty polls Read was %d frames deep", d)
	}
	if n := conns.Load(); n > 2 {
		t.Errorf("31 polls opened %d connections; each empty poll held its own open", n)
	}
}

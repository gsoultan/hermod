// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package redis

import (
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gsoultan/hermod/pkg/comm/message"
	"github.com/gsoultan/hermod/pkg/infra/rediskv"
)

func deadAddr(t *testing.T) string {
	t.Helper()
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close()
	return addr
}

func TestNewRefusesAnEmptyAddress(t *testing.T) {
	// Before, an empty address reached go-redis, which dialled localhost:6379.
	_, err := New(map[string]string{"stream": "s"}, nil)
	if err == nil || !strings.Contains(err.Error(), "address is required") {
		t.Fatalf("New(no addr) = %v, want an 'address is required' error", err)
	}
}

func TestNewRefusesAnEmptyStream(t *testing.T) {
	_, err := New(map[string]string{"addr": "h:1"}, nil)
	if err == nil || !strings.Contains(err.Error(), "stream is required") {
		t.Fatalf("New(no stream) = %v, want a 'stream is required' error", err)
	}
}

func TestPingExplainsAConnectionRefused(t *testing.T) {
	snk, err := New(map[string]string{"addr": deadAddr(t), "stream": "s"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer snk.Close()
	err = snk.Ping(t.Context())
	var ce *rediskv.ConnError
	if !errors.As(err, &ce) {
		t.Fatalf("Ping = %v, want a *rediskv.ConnError", err)
	}
	if !strings.Contains(err.Error(), "What to check:") {
		t.Fatalf("no guidance in:\n%s", err)
	}
}

func TestWriteExplainsAConnectionRefused(t *testing.T) {
	snk, err := New(map[string]string{"addr": deadAddr(t), "stream": "s"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer snk.Close()
	m := message.AcquireMessage()
	defer m.Release()
	m.SetPayload([]byte(`{"a":1}`))
	var ce *rediskv.ConnError
	if err := snk.Write(t.Context(), m); !errors.As(err, &ce) {
		t.Fatalf("Write = %v, want a *rediskv.ConnError", err)
	}
}

func TestWriteUsesTheConfiguredDatabaseAndURL(t *testing.T) {
	mr := miniredis.RunT(t)
	mr.RequireUserAuth("app", "pw")
	snk, err := New(map[string]string{"addr": "redis://app:pw@" + mr.Addr() + "/2", "stream": "events"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer snk.Close()
	m := message.AcquireMessage()
	defer m.Release()
	m.SetPayload([]byte(`{"a":1}`))
	if err := snk.Write(t.Context(), m); err != nil {
		t.Fatalf("Write: %v", err)
	}
	mr.Select(2)
	entries, err := mr.Stream("events")
	if err != nil || len(entries) != 1 {
		t.Fatalf("events in db 2 = %d entries, %v; want 1", len(entries), err)
	}
	if got := entries[0].Values; len(got) != 2 || got[0] != "data" || got[1] != `{"a":1}` {
		t.Fatalf("entry = %q, want data and the payload", got)
	}
}

// A message written twice under one ID is published once: the second write
// finds the idempotency key SET NX left and reports a dedup. On go-redis this
// read SETNX's boolean; on caduceus it reads SET NX's OK or nil.
func TestWriteSkipsAMessageItHasAlreadyPublished(t *testing.T) {
	mr := miniredis.RunT(t)
	snk, err := New(map[string]string{"addr": mr.Addr(), "stream": "events"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer snk.Close()
	for i, wantDedup := range []bool{false, true} {
		m := message.AcquireMessage()
		m.SetID("order-7")
		m.SetPayload([]byte(`{"a":1}`))
		if err := snk.Write(t.Context(), m); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
		m.Release()
		if dedup, _ := snk.LastWriteIdempotent(); dedup != wantDedup {
			t.Fatalf("write %d: dedup = %v, want %v", i, dedup, wantDedup)
		}
	}
	entries, err := mr.Stream("events")
	if err != nil || len(entries) != 1 {
		t.Fatalf("events = %d entries, %v; want 1", len(entries), err)
	}
	if ttl := mr.TTL("hermod:idemp:events:order-7"); ttl != 24*time.Hour {
		t.Fatalf("idempotency key TTL = %v, want 24h", ttl)
	}
}

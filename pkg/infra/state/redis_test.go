// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package state

import (
	"context"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gsoultan/hermod"
)

// The Redis store runs the contract on every test run, against miniredis, so
// the client underneath it is checked without a server: a missing key is no
// value and no error, which the client reports as its own nil error.
func TestRedisStateStoreContractOnMiniredis(t *testing.T) {
	RunStoreContract(t, "redis-miniredis", func(t *testing.T) hermod.StateStore {
		t.Helper()
		mr := miniredis.RunT(t)
		mr.RequireAuth("pw")
		s, err := NewRedisStateStore(mr.Addr(), "pw", 3, fmt.Sprintf("hermod-test/%d/", time.Now().UnixNano()), 0)
		if err != nil {
			t.Fatalf("NewRedisStateStore: %v", err)
		}
		return s
	})
}

func TestRedisStateStoreWritesWithItsTTLInItsDatabase(t *testing.T) {
	mr := miniredis.RunT(t)
	s, err := NewRedisStateStore(mr.Addr(), "", 3, "p/", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Set(context.Background(), "k", []byte("v")); err != nil {
		t.Fatalf("Set: %v", err)
	}
	mr.Select(3)
	if got, _ := mr.Get("p/k"); got != "v" {
		t.Fatalf("p/k in db 3 = %q, want v", got)
	}
	if ttl := mr.TTL("p/k"); ttl != time.Minute {
		t.Fatalf("TTL = %v, want 1m", ttl)
	}
}

// A server that accepts and then never answers fails a call that has no
// deadline of its own. The go-redis client the store used before applied a
// three-second read timeout; caduceus bounds a call only by its context, so
// without this a stuck server held the caller forever.
func TestRedisStateStoreBoundsACallWithoutADeadline(t *testing.T) {
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			t.Cleanup(func() { _ = c.Close() })
		}
	}()
	s, err := NewRedisStateStore(l.Addr().String(), "", 0, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if _, err := s.Get(context.Background(), "k"); err == nil {
		t.Fatal("Get against a silent server succeeded")
	}
	if took := time.Since(start); took > redisCallTimeout+2*time.Second {
		t.Fatalf("Get took %v, want about %v", took, redisCallTimeout)
	}
}

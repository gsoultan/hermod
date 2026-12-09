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
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gsoultan/caduceus/redis"
)

func newSource(t *testing.T, mr *miniredis.Miniredis) *RedisSource {
	t.Helper()
	s := NewRedisSource(mr.Addr(), "", "orders", "hermod")
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestReadDeliversAnEntryAndAckClearsItsPending(t *testing.T) {
	mr := miniredis.RunT(t)
	s := newSource(t, mr)
	if err := s.Ping(t.Context()); err != nil {
		t.Fatalf("Ping: %v", err)
	}
	// The first Read creates the group at 0, so an entry added before it is
	// still delivered.
	if _, err := mr.XAdd("orders", "1-1", []string{"data", `{"order_id":7}`}); err != nil {
		t.Fatal(err)
	}
	msg, err := s.Read(t.Context())
	if err != nil || msg == nil {
		t.Fatalf("Read = %v, %v; want the entry", msg, err)
	}
	if msg.ID() != "1-1" || msg.Data()["order_id"] != float64(7) {
		t.Fatalf("message = %s %v, want 1-1 with order_id 7", msg.ID(), msg.Data())
	}
	if got := msg.Metadata()["redis_stream"]; got != "orders" {
		t.Errorf("redis_stream = %q", got)
	}
	if err := s.Ack(t.Context(), msg); err != nil {
		t.Fatalf("Ack: %v", err)
	}
	c, err := redis.NewClient(&redis.Config{Address: mr.Addr()})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	pending, err := c.Do(t.Context(), "XPENDING", "orders", "hermod")
	if err != nil {
		t.Fatalf("XPENDING: %v", err)
	}
	if count, _ := pending.([]any)[0].(int64); count != 0 {
		t.Fatalf("pending after Ack = %v, want 0", pending)
	}
}

func TestReadWithNothingNewAnswersNoMessage(t *testing.T) {
	mr := miniredis.RunT(t)
	s := newSource(t, mr)
	msg, err := s.Read(t.Context())
	if err != nil || msg != nil {
		t.Fatalf("Read on an empty stream = %v, %v; want nil, nil", msg, err)
	}
}

// A group that already exists is not an error: the source restarts onto it.
func TestReadJoinsAGroupThatExists(t *testing.T) {
	mr := miniredis.RunT(t)
	if _, err := mr.XAdd("orders", "1-1", []string{"data", "x"}); err != nil {
		t.Fatal(err)
	}
	first := newSource(t, mr)
	if _, err := first.Read(t.Context()); err != nil {
		t.Fatalf("first Read: %v", err)
	}
	second := newSource(t, mr)
	if _, err := second.Read(t.Context()); err != nil {
		t.Fatalf("Read with the group already there: %v", err)
	}
}

func TestSampleReadsTheLatestEntry(t *testing.T) {
	mr := miniredis.RunT(t)
	for _, id := range []string{"1-1", "2-1"} {
		if _, err := mr.XAdd("orders", id, []string{"data", `{"id":"` + id + `"}`}); err != nil {
			t.Fatal(err)
		}
	}
	msg, err := newSource(t, mr).Sample(t.Context(), "")
	if err != nil {
		t.Fatalf("Sample: %v", err)
	}
	if msg.ID() != "2-1" || msg.Data()["id"] != "2-1" {
		t.Fatalf("Sample = %s %v, want 2-1", msg.ID(), msg.Data())
	}
}

func TestIsReadyTellsAMissingStreamFromAKeyOfAnotherType(t *testing.T) {
	mr := miniredis.RunT(t)
	s := newSource(t, mr)
	if err := s.IsReady(t.Context()); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("IsReady without the stream = %v", err)
	}
	mr.Set("orders", "a string")
	if err := s.IsReady(t.Context()); err == nil || !strings.Contains(err.Error(), "type is 'string'") {
		t.Fatalf("IsReady on a string key = %v", err)
	}
	mr.Del("orders")
	if _, err := mr.XAdd("orders", "1-1", []string{"a", "b"}); err != nil {
		t.Fatal(err)
	}
	if err := s.IsReady(t.Context()); err != nil {
		t.Fatalf("IsReady on a stream = %v", err)
	}
}

// XREADGROUP answers with a map over RESP3 and with an array of pairs over
// RESP2; both carry the same entries.
func TestStreamEntriesReadsBothProtocols(t *testing.T) {
	entries := []any{[]any{"1-1", []any{"data", "x", "n", int64(2)}}}
	for name, reply := range map[string]any{
		"resp3": redis.Map{"orders": entries},
		"resp2": []any{[]any{"orders", entries}},
	} {
		got, err := streamEntries(reply, "orders")
		if err != nil || len(got) != 1 {
			t.Fatalf("%s: %v, %v", name, got, err)
		}
		if got[0].ID != "1-1" || got[0].Values["data"] != "x" || got[0].Values["n"] != "2" {
			t.Errorf("%s: entry = %+v", name, got[0])
		}
	}
	if got, err := streamEntries(nil, "orders"); err != nil || got != nil {
		t.Errorf("a timed-out read = %v, %v; want none", got, err)
	}
}

// A server that accepts and never answers fails a Read that has no deadline
// of its own, as the source's earlier client did with its read timeout;
// caduceus bounds a call only by its context.
func TestReadAgainstASilentServerGivesUp(t *testing.T) {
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
	s := NewRedisSource(l.Addr().String(), "", "orders", "hermod")
	t.Cleanup(func() { _ = s.Close() })
	start := time.Now()
	if _, err := s.Read(context.Background()); err == nil {
		t.Fatal("Read against a silent server succeeded")
	}
	if took, limit := time.Since(start), readBlock+callTimeout+2*time.Second; took > limit {
		t.Fatalf("Read took %v, want under %v", took, limit)
	}
}

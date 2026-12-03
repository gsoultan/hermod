// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package advanced

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/message"
)

// memStore is a StateStore in memory that counts what it holds.
type memStore struct {
	mu   sync.Mutex
	data map[string][]byte
}

func (s *memStore) Get(_ context.Context, k string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.data[k], nil
}

func (s *memStore) Set(_ context.Context, k string, v []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data[k] = v
	return nil
}

func (s *memStore) Delete(_ context.Context, k string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.data, k)
	return nil
}

func (s *memStore) len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.data)
}

func (t *AggregateTransformer) stateCount() int {
	n := 0
	t.states.Range(func(_, _ any) bool { n++; return true })
	return n
}

// Every tumbling and sliding window was a new key in the transformer's state
// map, and in the state store when persistent, and nothing ever removed one: a
// workflow aggregating per minute grew by a window per minute (per group) for
// as long as Hermod ran, and the store with it. Windows that can no longer
// receive a message are now dropped from memory and from the store.
func TestAggregate_ClosedWindowsAreDropped(t *testing.T) {
	for _, tc := range []struct {
		name   string
		config map[string]any
	}{
		{"tumbling", map[string]any{"field": "v", "type": "sum", "window": "1m", "windowType": "tumbling", "persistent": true}},
		{"sliding", map[string]any{"field": "v", "type": "sum", "window": "1m", "slide": "20s", "windowType": "sliding", "persistent": true}},
		{"session", map[string]any{"field": "v", "type": "sum", "window": "1m", "groupBy": "g", "persistent": true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clock := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
			tr := &AggregateTransformer{now: func() time.Time { return clock }}
			store := &memStore{data: map[string][]byte{}}
			ctx := context.WithValue(t.Context(), hermod.StateStoreKey, hermod.StateStore(store))
			ctx = context.WithValue(ctx, hermod.WorkflowIDKey, "wf")
			ctx = context.WithValue(ctx, hermod.NodeIDKey, "n")
			config, _ := tr.Prepare(tc.config)

			for i := range 500 {
				msg := message.AcquireMessage()
				msg.SetData("v", 1.0)
				msg.SetData("g", i) // a new session group each time
				if _, err := tr.Transform(ctx, msg, config); err != nil {
					t.Fatal(err)
				}
				message.ReleaseMessage(msg)
				clock = clock.Add(30 * time.Second)
			}

			// 500 messages, 30s apart, span 250 minutes. At most the windows
			// still open at the end (plus one sweep interval) may remain.
			if n := tr.stateCount(); n > 10 {
				t.Errorf("%d window states held in memory, want only the open ones", n)
			}
			if n := store.len(); n > 10 {
				t.Errorf("%d window states left in the store, want only the open ones", n)
			}
		})
	}
}

// Closing a window must not change what an open one reports.
func TestAggregate_TumblingStillSumsWithinAWindow(t *testing.T) {
	clock := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	tr := &AggregateTransformer{now: func() time.Time { return clock }}
	config, _ := tr.Prepare(map[string]any{"field": "v", "type": "sum", "window": "1m", "windowType": "tumbling"})
	ctx := context.WithValue(t.Context(), hermod.WorkflowIDKey, "wf")

	sum := func() float64 {
		msg := message.AcquireMessage()
		defer message.ReleaseMessage(msg)
		msg.SetData("v", 2.0)
		if _, err := tr.Transform(ctx, msg, config); err != nil {
			t.Fatal(err)
		}
		return msg.Data()["v_sum"].(float64)
	}
	if got := sum(); got != 2 {
		t.Fatalf("first = %v, want 2", got)
	}
	clock = clock.Add(10 * time.Second)
	if got := sum(); got != 4 {
		t.Fatalf("same window = %v, want 4", got)
	}
	clock = clock.Add(2 * time.Minute)
	if got := sum(); got != 2 {
		t.Fatalf("next window = %v, want 2", got)
	}
}

// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package registry

import (
	"context"
	"sync"
	"testing"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/testutil"
	"github.com/gsoultan/hermod/pkg/comm/message"
)

// ackingSource keeps a state the test sets, and acknowledges everything.
type ackingSource struct {
	hermod.Source
	mu    sync.Mutex
	state map[string]string
}

func (s *ackingSource) Ack(context.Context, hermod.Message) error { return nil }
func (s *ackingSource) GetState() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}
func (s *ackingSource) SetState(map[string]string) {}
func (s *ackingSource) set(st map[string]string) {
	s.mu.Lock()
	s.state = st
	s.mu.Unlock()
}

type countingStateStorage struct {
	testutil.BaseMockStorage
	mu     sync.Mutex
	writes int
}

func (m *countingStateStorage) UpdateSourceState(context.Context, string, map[string]string) error {
	m.mu.Lock()
	m.writes++
	m.mu.Unlock()
	return nil
}

// A source's state was written to storage on every acknowledgement, changed
// or not. For a source whose state moves with each change, as MySQL's binlog
// position does, that is the point; for one whose state is fixed while it
// runs, such as the server a PostgreSQL source is reading, it was one storage
// write per change for nothing. An unchanged state is not written again.
func TestAnUnchangedSourceStateIsNotWrittenOnEveryAck(t *testing.T) {
	inner := &ackingSource{state: map[string]string{"server": "a"}}
	store := &countingStateStorage{}
	src := &statefulSource{Source: inner, registry: NewRegistry(store), sourceID: "s1"}
	msg := message.AcquireMessage()
	defer message.ReleaseMessage(msg)

	for range 3 {
		if err := src.Ack(t.Context(), msg); err != nil {
			t.Fatal(err)
		}
	}
	if store.writes != 1 {
		t.Fatalf("%d writes for an unchanged state, want 1", store.writes)
	}

	inner.set(map[string]string{"server": "b"})
	if err := src.Ack(t.Context(), msg); err != nil {
		t.Fatal(err)
	}
	if store.writes != 2 {
		t.Fatalf("%d writes after the state changed, want 2", store.writes)
	}
}

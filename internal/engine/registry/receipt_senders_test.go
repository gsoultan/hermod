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
	"maps"
	"strings"
	"sync"
	"testing"

	"github.com/gsoultan/hermod/internal/storage"
)

// receiptSinkStorage holds saved sinks by id, and takes edits to them.
type receiptSinkStorage struct {
	*pipeStorage
	mu    sync.Mutex
	sinks map[string]storage.Sink
}

func (s *receiptSinkStorage) GetSink(_ context.Context, id string) (storage.Sink, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	snk, ok := s.sinks[id]
	if !ok {
		return storage.Sink{}, storage.ErrNotFound
	}
	snk.Config = maps.Clone(snk.Config)
	return snk, nil
}

func (s *receiptSinkStorage) UpdateSink(_ context.Context, snk storage.Sink) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sinks[snk.ID] = snk
	return nil
}

func newReceiptRegistry() (*Registry, *receiptSinkStorage) {
	store := &receiptSinkStorage{pipeStorage: newPipeStorage(), sinks: map[string]storage.Sink{
		"tg":  {ID: "tg", Type: "telegram", VHost: "acme", Config: map[string]string{"token": "1:a", "chat_id": "5"}},
		"pg":  {ID: "pg", Type: "postgres", VHost: "acme", Config: map[string]string{}},
		"tg2": {ID: "tg2", Type: "telegram", VHost: "other", Config: map[string]string{"token": "1:a", "chat_id": "5"}},
	}}
	return NewRegistry(store), store
}

// The send-and-record step sends through a saved connection. It is built
// once and reused — a sink per message would redo its setup every time — and
// rebuilt once the connection is edited.
func TestReceiptSenderIsBuiltOnceAndRebuiltAfterAnEdit(t *testing.T) {
	reg, store := newReceiptRegistry()
	ctx := t.Context()
	first, err := reg.ReceiptSender(ctx, "acme", "tg")
	if err != nil {
		t.Fatalf("ReceiptSender: %v", err)
	}
	again, err := reg.ReceiptSender(ctx, "acme", "tg")
	if err != nil || again != first {
		t.Fatalf("second call = %v, %v; want the same sender", again, err)
	}
	snk, _ := store.GetSink(ctx, "tg")
	snk.Config["chat_id"] = "6"
	if err := reg.UpdateSink(ctx, snk); err != nil {
		t.Fatalf("UpdateSink: %v", err)
	}
	rebuilt, err := reg.ReceiptSender(ctx, "acme", "tg")
	if err != nil || rebuilt == first {
		t.Fatalf("after an edit = %v, %v; want a new sender", rebuilt, err)
	}
}

// A workflow may only send through its own vhost's connections: another
// vhost's bot token or gateway key is not its to use. And only a connection
// that can report an answer can be used at all.
func TestReceiptSenderRefusesWhatTheStepCannotUse(t *testing.T) {
	reg, _ := newReceiptRegistry()
	for _, tc := range []struct{ vhost, id, want string }{
		{"acme", "tg2", "vhost"},
		{"acme", "pg", "postgres"},
		{"acme", "missing", "missing"},
	} {
		if _, err := reg.ReceiptSender(t.Context(), tc.vhost, tc.id); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("ReceiptSender(%s, %s) = %v, want an error naming %q", tc.vhost, tc.id, err, tc.want)
		}
	}
}

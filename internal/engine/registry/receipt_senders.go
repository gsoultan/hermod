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
	"fmt"
	"sync"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/factory"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/comm/transformer/lookup"
)

// receiptSenderCache holds the connections the send-and-record step sends
// through, built once per saved sink and rebuilt when the sink is edited. Its
// zero value is ready to use.
type receiptSenderCache struct {
	mu      sync.Mutex
	senders map[string]cachedReceiptSender
}

type cachedReceiptSender struct {
	saved  storage.Sink
	sender lookup.ReceiptSender
	sink   hermod.Sink
}

// ReceiptSender is the saved sink id as a connection that reports what the
// provider answered: a panmail sink or a Telegram bot. A sink of another vhost
// is refused, because its credentials are not the workflow's to use.
func (r *Registry) ReceiptSender(ctx context.Context, vhost, id string) (lookup.ReceiptSender, error) {
	saved, err := r.GetSinkConfig(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("connection %q: %w", id, err)
	}
	if saved.VHost != vhost {
		return nil, fmt.Errorf("connection %q belongs to another vhost, so this workflow cannot send through it", id)
	}

	c := &r.receiptSenders
	c.mu.Lock()
	defer c.mu.Unlock()
	if cached, ok := c.senders[id]; ok &&
		!connectorChanged(cached.saved.VHost, cached.saved.Type, cached.saved.Config, saved.VHost, saved.Type, saved.Config) {
		return cached.sender, nil
	}

	resolved, err := r.resolveSecrets(ctx, saved.VHost, saved.Config)
	if err != nil {
		return nil, fmt.Errorf("connection %q: %w", id, err)
	}
	// Undecorated: the retry decorator would send a Telegram message twice
	// after an unknown outcome, and the step's own failure handling decides.
	snk, err := factory.CreateSinkForStep(factory.SinkConfig{ID: saved.ID, Type: saved.Type, VHost: saved.VHost, Config: resolved})
	if err != nil {
		return nil, fmt.Errorf("connection %q: %w", id, err)
	}
	sender, ok := snk.(lookup.ReceiptSender)
	if !ok {
		_ = snk.Close()
		return nil, fmt.Errorf("connection %q is a %s sink, which cannot report what it sent; pick a panmail or Telegram connection", id, saved.Type)
	}
	if old, ok := c.senders[id]; ok {
		_ = old.sink.Close()
	}
	if c.senders == nil {
		c.senders = make(map[string]cachedReceiptSender)
	}
	c.senders[id] = cachedReceiptSender{saved: saved, sender: sender, sink: snk}
	return sender, nil
}

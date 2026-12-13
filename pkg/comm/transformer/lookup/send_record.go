// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package lookup

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/transformer"
	"github.com/gsoultan/hermod/pkg/comm/transformer/core"
	"github.com/gsoultan/hermod/pkg/infra/sqlutil"
)

func init() {
	transformer.Register("send_record", &SendRecordTransformer{})
}

// SendRecordTransformer sends the message through a saved connection — a
// panmail sink (email, FCM push or WhatsApp) or a Telegram bot — and writes
// what the provider answered into the message, then passes it on. The message
// id in that answer is what every later webhook and status call is keyed by,
// so a sink further on can store it next to the row that caused the send.
type SendRecordTransformer struct{}

// ReceiptSender is a connection that reports what the far side answered.
type ReceiptSender interface {
	SendReceipt(ctx context.Context, msg hermod.Message) (map[string]any, error)
}

// receiptSenders is what the step needs from the registry: the saved sink,
// built once and reused, refused when it is not in the message's vhost.
type receiptSenders interface {
	ReceiptSender(ctx context.Context, vhost, sinkID string) (ReceiptSender, error)
}

// defaultSendRecordField is where the answer goes when the node names no field.
const defaultSendRecordField = "sent"

// Transform sends msg and records the answer.
func (t *SendRecordTransformer) Transform(ctx context.Context, msg hermod.Message, config map[string]any) (hermod.Message, error) {
	if msg == nil {
		return nil, nil
	}
	sinkID := strings.TrimSpace(core.GetConfigString(config, "sinkId"))
	if sinkID == "" {
		return msg, errors.New("send_record: pick the connection to send through")
	}
	target := strings.TrimSpace(core.GetConfigString(config, "targetField"))
	if target == "" {
		target = defaultSendRecordField
	}

	// A preview must not message a real customer, so it sends nothing and
	// builds no connection.
	if sqlutil.Sandboxed(ctx) {
		msg.SetData(target, map[string]any{"ok": true, "preview": true})
		return msg, nil
	}

	registry, ok := ctx.Value(hermod.RegistryKey).(receiptSenders)
	if !ok {
		return msg, errors.New("send_record: registry not found in context")
	}
	vhost := ""
	if scoped, ok := msg.(hermod.VHostScoped); ok {
		vhost = scoped.VHost()
	}
	// A connection that cannot be used is a broken step, not a refused
	// message, so it fails whatever onRefusal says.
	sender, err := registry.ReceiptSender(ctx, vhost, sinkID)
	if err != nil {
		return msg, fmt.Errorf("send_record: %w", err)
	}

	receipt, err := sender.SendReceipt(ctx, msg)
	if err != nil {
		if !strings.EqualFold(strings.TrimSpace(core.GetConfigString(config, "onRefusal")), "record") {
			return msg, fmt.Errorf("send_record: %w", err)
		}
		msg.SetData(target, map[string]any{"ok": false, "error": err.Error()})
		return msg, nil
	}
	recorded := make(map[string]any, len(receipt)+1)
	for k, v := range receipt {
		recorded[k] = v
	}
	recorded["ok"] = true
	msg.SetData(target, recorded)
	return msg, nil
}

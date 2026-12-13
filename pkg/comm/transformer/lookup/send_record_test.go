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
	"strings"
	"testing"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/message"
	"github.com/gsoultan/hermod/pkg/infra/sqlutil"
)

// fakeReceiptSender answers like a panmail or Telegram sink.
type fakeReceiptSender struct {
	sent    int
	receipt map[string]any
	err     error
}

func (f *fakeReceiptSender) SendReceipt(_ context.Context, _ hermod.Message) (map[string]any, error) {
	f.sent++
	return f.receipt, f.err
}

// fakeSenders is the registry: one sender per saved sink id, in a vhost.
type fakeSenders struct {
	vhost   string
	senders map[string]*fakeReceiptSender
}

func (f fakeSenders) ReceiptSender(_ context.Context, vhost, id string) (ReceiptSender, error) {
	if vhost != f.vhost {
		return nil, errors.New("sink is in another vhost")
	}
	s, ok := f.senders[id]
	if !ok {
		return nil, errors.New("no such sink")
	}
	return s, nil
}

func sendRecordFixture(sender *fakeReceiptSender) (context.Context, hermod.Message) {
	reg := fakeSenders{vhost: "acme", senders: map[string]*fakeReceiptSender{"wa-1": sender}}
	ctx := context.WithValue(context.Background(), hermod.RegistryKey, reg)
	msg := message.AcquireMessage()
	msg.SetVHost("acme")
	msg.SetData("phone", "6281")
	return ctx, msg
}

// The step sends through a saved connection and writes what the provider
// answered into the message, so the next node — a PostgreSQL sink, say — can
// store the message id that every later webhook is keyed by.
func TestSendRecord_WritesTheReceiptIntoTheMessage(t *testing.T) {
	sender := &fakeReceiptSender{receipt: map[string]any{"channel": "whatsapp", "message_id": "wa-9"}}
	ctx, msg := sendRecordFixture(sender)
	defer msg.Release()

	out, err := (&SendRecordTransformer{}).Transform(ctx, msg, map[string]any{"sinkId": "wa-1", "targetField": "wa"})
	if err != nil {
		t.Fatalf("Transform: %v", err)
	}
	got, _ := out.Data()["wa"].(map[string]any)
	if got["message_id"] != "wa-9" || got["ok"] != true {
		t.Errorf("wa = %v, want the receipt with ok", out.Data()["wa"])
	}
	if out.Data()["phone"] != "6281" {
		t.Error("the row's own fields were lost")
	}
	if sender.sent != 1 {
		t.Errorf("sent %d times, want once", sender.sent)
	}
}

func TestSendRecord_DefaultsTheTargetField(t *testing.T) {
	sender := &fakeReceiptSender{receipt: map[string]any{"message_id": "m"}}
	ctx, msg := sendRecordFixture(sender)
	defer msg.Release()
	out, err := (&SendRecordTransformer{}).Transform(ctx, msg, map[string]any{"sinkId": "wa-1"})
	if err != nil {
		t.Fatalf("Transform: %v", err)
	}
	if _, ok := out.Data()[defaultSendRecordField].(map[string]any); !ok {
		t.Errorf("data = %v, want the receipt under %q", out.Data(), defaultSendRecordField)
	}
}

// By default a refused send fails the step, so the workflow's retry and
// dead-letter handling apply. With onRefusal "record" the refusal is written
// instead and the row carries on — so a table can hold the failures too.
func TestSendRecord_ARefusalFailsOrIsRecorded(t *testing.T) {
	sender := &fakeReceiptSender{err: errors.New("chat not found")}

	ctx, msg := sendRecordFixture(sender)
	if _, err := (&SendRecordTransformer{}).Transform(ctx, msg, map[string]any{"sinkId": "wa-1"}); err == nil {
		t.Fatal("Transform succeeded on a refusal with onRefusal unset")
	}
	msg.Release()

	ctx, msg = sendRecordFixture(sender)
	defer msg.Release()
	out, err := (&SendRecordTransformer{}).Transform(ctx, msg, map[string]any{"sinkId": "wa-1", "onRefusal": "record"})
	if err != nil {
		t.Fatalf("Transform with onRefusal record: %v", err)
	}
	got, _ := out.Data()[defaultSendRecordField].(map[string]any)
	if got["ok"] != false || !strings.Contains(got["error"].(string), "chat not found") {
		t.Errorf("receipt = %v, want ok false and the error", got)
	}
}

// A preview must not message a real customer. It passes the row on with a
// receipt that says nothing was sent.
func TestSendRecord_APreviewSendsNothing(t *testing.T) {
	sender := &fakeReceiptSender{receipt: map[string]any{"message_id": "m"}}
	ctx, msg := sendRecordFixture(sender)
	defer msg.Release()
	ctx = sqlutil.WithSandbox(ctx, &sqlutil.Sandbox{})
	out, err := (&SendRecordTransformer{}).Transform(ctx, msg, map[string]any{"sinkId": "wa-1"})
	if err != nil {
		t.Fatalf("Transform: %v", err)
	}
	if sender.sent != 0 {
		t.Fatalf("a preview sent %d messages", sender.sent)
	}
	got, _ := out.Data()[defaultSendRecordField].(map[string]any)
	if got["preview"] != true {
		t.Errorf("receipt = %v, want it marked as a preview", got)
	}
}

// A connection of another vhost, or none, is refused even with onRefusal
// "record": that is a broken step, not a refused message.
func TestSendRecord_RefusesAConnectionItCannotUse(t *testing.T) {
	for name, cfg := range map[string]map[string]any{
		"no sink":      {},
		"unknown sink": {"sinkId": "nope", "onRefusal": "record"},
		"other vhost":  {"sinkId": "wa-1", "onRefusal": "record"},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, msg := sendRecordFixture(&fakeReceiptSender{})
			defer msg.Release()
			if name == "other vhost" {
				msg.(hermod.VHostScoped).SetVHost("other")
			}
			if _, err := (&SendRecordTransformer{}).Transform(ctx, msg, cfg); err == nil {
				t.Fatal("Transform succeeded")
			}
		})
	}
}

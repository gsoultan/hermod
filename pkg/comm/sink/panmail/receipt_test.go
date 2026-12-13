// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package panmail

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"testing"

	"github.com/gsoultan/hermod"
)

// Send is Write that also returns what the gateway answered, so a workflow
// step can carry the message id — the key every later webhook and status call
// uses — downstream, into a table, say.
func TestSend_PushReturnsTheGatewaysReceipt(t *testing.T) {
	srv, _ := channelGateway(t, sendPushPath, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"messageId":"push-1","deliveries":[` +
			`{"id":"d1","targetDisplay":"tok…abc","platform":"PUSH_PLATFORM_ANDROID","outcome":"PUSH_OUTCOME_QUEUED"},` +
			`{"id":"d2","targetDisplay":"tok…def","outcome":"PUSH_OUTCOME_INVALID_TOKEN","errorCode":"UNREGISTERED"}]}`))
	})
	sink, err := New(pushConfig(srv.URL), nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	receipt, err := sink.Send(context.Background(), channelMessage())
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if receipt.Channel != ChannelPush || receipt.MessageID != "push-1" || receipt.Duplicate || receipt.Suppressed {
		t.Fatalf("receipt = %+v, want a new push-1", receipt)
	}
	if len(receipt.Deliveries) != 2 {
		t.Fatalf("deliveries = %+v, want two", receipt.Deliveries)
	}
	d := receipt.Deliveries[1]
	if d.ID != "d2" || d.Target != "tok…def" || d.Outcome != "PUSH_OUTCOME_INVALID_TOKEN" || d.ErrorCode != "UNREGISTERED" {
		t.Errorf("delivery = %+v, want d2's outcome and error", d)
	}
}

func TestSend_WhatsAppReturnsTheGatewaysReceipt(t *testing.T) {
	srv, _ := channelGateway(t, sendWhatsAppPath, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"duplicate":true,"message":{"id":"wa-1","bulkState":"","deliveries":[` +
			`{"id":"wd1","toNumber":"6281","outcome":"WHATS_APP_OUTCOME_QUEUED","status":"WHATS_APP_STATUS_PENDING"}]}}`))
	})
	sink, err := New(whatsAppConfig(srv.URL), nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	receipt, err := sink.Send(context.Background(), channelMessage())
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if receipt.Channel != ChannelWhatsApp || receipt.MessageID != "wa-1" || !receipt.Duplicate {
		t.Fatalf("receipt = %+v, want wa-1 answered as a duplicate", receipt)
	}
	if len(receipt.Deliveries) != 1 || receipt.Deliveries[0].Target != "6281" {
		t.Errorf("deliveries = %+v, want the number", receipt.Deliveries)
	}
}

// A send the local claim suppressed never reached the gateway. The receipt
// says so, rather than passing on an empty id as if one had been sent.
func TestSend_SuppressedByTheClaimSaysSo(t *testing.T) {
	srv, received := channelGateway(t, sendPushPath, pushAccepted)
	sink, err := New(pushConfig(srv.URL), nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	store := newMemStore()
	sink.EnableIdempotency(true)
	sink.SetIdempotencyStore(store)
	if _, err := sink.Send(context.Background(), channelMessage()); err != nil {
		t.Fatalf("first Send: %v", err)
	}
	receipt, err := sink.Send(context.Background(), channelMessage())
	if err != nil {
		t.Fatalf("second Send: %v", err)
	}
	if !receipt.Suppressed || receipt.MessageID != "" {
		t.Errorf("receipt = %+v, want it marked suppressed", receipt)
	}
	if len(*received) != 1 {
		t.Errorf("gateway saw %d sends, want one", len(*received))
	}
}

// The map is what a step writes into the message: plain types only, so any
// sink downstream can store it.
func TestReceipt_FieldsArePlainValues(t *testing.T) {
	r := Receipt{Channel: ChannelPush, MessageID: "m", Deliveries: []Delivery{{ID: "d", Outcome: "Q"}}}
	got := r.Fields()
	if got["channel"] != "push" || got["message_id"] != "m" || got["duplicate"] != false || got["suppressed"] != false {
		t.Errorf("fields = %v", got)
	}
	ds, ok := got["deliveries"].([]any)
	if !ok || len(ds) != 1 || ds[0].(map[string]any)["outcome"] != "Q" {
		t.Errorf("deliveries = %#v, want plain maps", got["deliveries"])
	}
}

// The sink answers a continuing sink node with Send's receipt as Fields,
// under "sent" unless the workflow names another field.
var _ hermod.AnsweringSink = (*Sink)(nil)

func TestWriteAnswer_IsTheReceiptsFields(t *testing.T) {
	srv, _ := channelGateway(t, sendPushPath, pushAccepted)
	sink, err := New(pushConfig(srv.URL), nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	got, err := sink.WriteAnswer(context.Background(), channelMessage())
	if err != nil {
		t.Fatalf("WriteAnswer: %v", err)
	}
	if got["message_id"] != "push-1" || got["channel"] != "push" {
		t.Errorf("fields = %v", got)
	}
	if f := sink.AnswerField(); f != "sent" {
		t.Errorf("AnswerField = %q, want sent", f)
	}
}

// A continuing sink is written from many records at once (up to the engine's
// in-flight limit), all through one Sink. Every caller must get its own
// answer, with no shared state between the sends.
func TestWriteAnswer_IsSafeFromManyGoroutines(t *testing.T) {
	for _, tc := range []struct {
		name string
		cfg  func(string) Config
		path string
		ok   func(http.ResponseWriter)
	}{
		{"push", pushConfig, sendPushPath, pushAccepted},
		{"whatsapp", whatsAppConfig, sendWhatsAppPath, whatsAppAccepted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, _ := channelGateway(t, tc.path, tc.ok)
			sink, err := New(tc.cfg(srv.URL), nil)
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			var wg sync.WaitGroup
			errs := make(chan error, 32)
			for i := range 32 {
				wg.Go(func() {
					msg := channelMessage()
					msg.id = fmt.Sprintf("ord-%d", i)
					got, err := sink.WriteAnswer(t.Context(), msg)
					if err == nil && (got["message_id"] == "" || got["channel"] != tc.name) {
						err = fmt.Errorf("answer %v", got)
					}
					if err != nil {
						errs <- err
					}
				})
			}
			wg.Wait()
			close(errs)
			for err := range errs {
				t.Error(err)
			}
		})
	}
}

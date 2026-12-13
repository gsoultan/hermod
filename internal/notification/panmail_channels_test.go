// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package notification

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/gsoultan/hermod/internal/storage"
)

// channelGateway stands in for panmail's push and WhatsApp procedures,
// recording each request by the procedure it reached.
type channelGateway struct {
	mu  sync.Mutex
	got map[string][]map[string]any
	url string
}

func newChannelGateway(t *testing.T) *channelGateway {
	t.Helper()
	g := &channelGateway{got: map[string][]map[string]any{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var decoded map[string]any
		_ = json.Unmarshal(raw, &decoded)
		g.mu.Lock()
		g.got[r.URL.Path] = append(g.got[r.URL.Path], decoded)
		g.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/panmail.v1.PushService/SendPush":
			_, _ = w.Write([]byte(`{"messageId":"push-1"}`))
		case "/panmail.v1.WhatsAppService/SendWhatsApp":
			_, _ = w.Write([]byte(`{"message":{"id":"wa-1"}}`))
		default:
			_, _ = w.Write([]byte(`{"messageId":"msg-1","status":"EMAIL_EVENT_TYPE_PENDING"}`))
		}
	}))
	t.Cleanup(srv.Close)
	g.url = srv.URL
	return g
}

func (g *channelGateway) requests(path string) []map[string]any {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]map[string]any(nil), g.got[path]...)
}

// channelSettings has push and WhatsApp set up and email not, so a test sees
// that the two do not depend on the mail settings.
func channelSettings(url string) NotificationSettings {
	return NotificationSettings{
		PanmailURL:                url,
		PanmailAPIKey:             "key-123",
		PanmailPushProviderID:     "fcm-1",
		PanmailPushTopic:          "hermod-alerts",
		PanmailWhatsAppProviderID: "wa-number-1",
		PanmailWhatsAppTemplateID: "hermod_alert",
		PanmailWhatsAppLanguage:   "en",
		PanmailWhatsAppTo:         "6281111, 6282222",
	}
}

func TestPanmailProvider_SendsPushAndWhatsAppAlerts(t *testing.T) {
	gw := newChannelGateway(t)
	p := NewPanmailNotificationProvider(&settingsStorage{settings: channelSettings(gw.url)})

	wf := storage.Workflow{ID: "wf-1", Name: "Orders"}
	if err := p.Send(context.Background(), "Sink failing", "postgres: connection refused\nretrying", wf); err != nil {
		t.Fatalf("Send: %v", err)
	}

	pushes := gw.requests("/panmail.v1.PushService/SendPush")
	if len(pushes) != 1 {
		t.Fatalf("gateway saw %d pushes, want 1", len(pushes))
	}
	push := pushes[0]
	if push["providerId"] != "fcm-1" || push["topic"] != "hermod-alerts" {
		t.Errorf("push = %v, want provider fcm-1 to topic hermod-alerts", push)
	}
	if push["title"] != "[Hermod] Sink failing" {
		t.Errorf("title = %v", push["title"])
	}
	if body, _ := push["body"].(string); !strings.Contains(body, "connection refused") || !strings.Contains(body, "Orders") {
		t.Errorf("body = %q, want the message and the workflow", body)
	}
	if key, _ := push["idempotencyKey"].(string); key == "" {
		t.Error("the push carried no idempotency key; the gateway refuses one without")
	}

	sends := gw.requests("/panmail.v1.WhatsAppService/SendWhatsApp")
	if len(sends) != 1 {
		t.Fatalf("gateway saw %d WhatsApp sends, want 1", len(sends))
	}
	wa := sends[0]
	if wa["templateId"] != "hermod_alert" || wa["language"] != "en" {
		t.Errorf("send = %v", wa)
	}
	recipients, _ := wa["recipients"].([]any)
	if len(recipients) != 2 {
		t.Fatalf("recipients = %v, want two numbers", wa["recipients"])
	}
	values, _ := recipients[0].(map[string]any)["values"].([]any)
	if len(values) != 2 || values[0] != "[Hermod] Sink failing" {
		t.Fatalf("values = %v, want the title then the message", values)
	}
	if v, _ := values[1].(string); strings.ContainsAny(v, "\n\t") || !strings.Contains(v, "connection refused retrying") {
		t.Errorf("message value = %q, want it on one line — WhatsApp refuses a line break", v)
	}

	if got := gw.requests("/panmail.v1.EmailService/SendEmail"); len(got) != 0 {
		t.Errorf("gateway saw %d mails with email not set up", len(got))
	}
}

// Two alerts with the same words are two alerts: the second must not be
// answered by the gateway with the first because they shared a key.
func TestPanmailProvider_EachAlertHasItsOwnKey(t *testing.T) {
	gw := newChannelGateway(t)
	p := NewPanmailNotificationProvider(&settingsStorage{settings: channelSettings(gw.url)})
	for range 2 {
		if err := p.Send(context.Background(), "Same", "same", storage.Workflow{}); err != nil {
			t.Fatalf("Send: %v", err)
		}
	}
	pushes := gw.requests("/panmail.v1.PushService/SendPush")
	if len(pushes) != 2 || pushes[0]["idempotencyKey"] == pushes[1]["idempotencyKey"] {
		t.Fatalf("pushes = %v, want two with different keys", pushes)
	}
}

func TestTestWith_ReportsPushAndWhatsApp(t *testing.T) {
	gw := newChannelGateway(t)
	results := channelSettings(gw.url).TestWith(context.Background(), Literal)
	status := map[string]string{}
	for _, r := range results {
		status[r.Channel] = r.Status
	}
	if status["panmail_push"] != "ok" || status["panmail_whatsapp"] != "ok" {
		t.Fatalf("results = %+v, want panmail_push and panmail_whatsapp ok", results)
	}
	if status["panmail"] != "skipped" {
		t.Errorf("panmail email = %q, want skipped when it is not set up", status["panmail"])
	}
}

// The push takes a list of device tokens instead of a topic, for a team whose
// phones are registered one by one.
func TestPanmailProvider_PushToDeviceTokens(t *testing.T) {
	gw := newChannelGateway(t)
	settings := channelSettings(gw.url)
	settings.PanmailPushTopic = ""
	settings.PanmailPushTokens = "tok-a, tok-b"
	settings.PanmailWhatsAppProviderID = ""
	if err := settings.sendPanmailAlert(context.Background(), Literal, "T", "m", storage.Workflow{}); err != nil {
		t.Fatalf("send: %v", err)
	}
	pushes := gw.requests("/panmail.v1.PushService/SendPush")
	if len(pushes) != 1 {
		t.Fatalf("pushes = %d", len(pushes))
	}
	if d, _ := pushes[0]["devices"].([]any); len(d) != 2 {
		t.Errorf("devices = %v, want two tokens", pushes[0]["devices"])
	}
	if got := gw.requests("/panmail.v1.WhatsAppService/SendWhatsApp"); len(got) != 0 {
		t.Errorf("WhatsApp sent with no WhatsApp provider")
	}
}

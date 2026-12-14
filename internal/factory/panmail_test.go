// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package factory

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/message"
)

// panmailConfig is a sink that works, so each test can break exactly one thing.
func panmailConfig() SinkConfig {
	return SinkConfig{
		ID:   "panmail-1",
		Type: "panmail",
		Config: hermod.StringMap{
			"base_url":    "https://mail.example.com",
			"api_key":     "key-123",
			"provider_id": "prov-1",
			"from":        "noreply@example.com",
			"to":          "{{.email}}",
			"subject":     "Order {{.id}}",
			"html":        "<p>Thanks.</p>",
		},
	}
}

// The UI offers allowed_hosts; this is the test that the factory reads the same
// key, so a list typed into the form actually bounds the sink rather than
// leaving it refusing to start.
func TestCreateSink_PanmailReadsAllowedHosts(t *testing.T) {
	cfg := panmailConfig()
	cfg.Config["base_url"] = "https://{{.tenant}}.mail.example.com"

	if _, err := createSinkBase(cfg); err == nil {
		t.Fatal("a templated gateway url was accepted with no allowed_hosts")
	} else if !strings.Contains(err.Error(), "allowed hosts") {
		t.Fatalf("error %q does not say what is missing", err)
	}

	cfg.Config["allowed_hosts"] = "*.mail.example.com, mail.example.com"
	if _, err := createSinkBase(cfg); err != nil {
		t.Fatalf("createSinkBase with allowed_hosts: %v", err)
	}
}

// A templated api key is the same decision as a templated gateway: it says a
// row supplies the credential, and the allowlist is what bounds where it goes.
func TestCreateSink_PanmailTemplatedAPIKeyNeedsAllowedHosts(t *testing.T) {
	cfg := panmailConfig()
	cfg.Config["api_key"] = "{{.tenant_key}}"

	if _, err := createSinkBase(cfg); err == nil {
		t.Fatal("a templated api key was accepted with no allowed_hosts")
	}

	cfg.Config["allowed_hosts"] = "mail.example.com"
	if _, err := createSinkBase(cfg); err != nil {
		t.Fatalf("createSinkBase with allowed_hosts: %v", err)
	}
}

// Nothing above changes the ordinary case: a fixed gateway needs no allowlist.
func TestCreateSink_PanmailStaticGatewayNeedsNoAllowlist(t *testing.T) {
	if _, err := createSinkBase(panmailConfig()); err != nil {
		t.Fatalf("createSinkBase: %v", err)
	}
}

// The sink form writes these keys for a push sink. This test starts from them,
// goes through the factory, and asserts the push the gateway receives — the
// reachability test for the channel.
func TestCreateSink_PanmailPushFromTheFormKeys(t *testing.T) {
	received := make(chan map[string]any, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/panmail.v1.PushService/SendPush" {
			t.Errorf("posted to %s, want SendPush", r.URL.Path)
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		received <- body
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"messageId":"push-1"}`))
	}))
	t.Cleanup(srv.Close)

	cfg := SinkConfig{ID: "push-1", Type: "panmail", Config: hermod.StringMap{
		"channel":                 "push",
		"base_url":                srv.URL,
		"api_key":                 "key-123",
		"provider_id":             "fcm-1",
		"push_tokens":             "{{.token}}",
		"push_platform":           "ios",
		"push_title":              "Order {{.id}}",
		"push_body":               "Shipped",
		"push_image_url":          "https://img.example.com/a.png",
		"push_sound":              "default",
		"push_android_channel_id": "orders",
		"push_android_priority":   "high",
		"push_data_json":          `{"order":"{{.id}}"}`,
		"push_collapse_key":       "order",
		"push_ttl":                "1h",
		"push_recipient_id":       "{{.user}}",
		"metadata_json":           `{"src":"hermod"}`,
	}}
	sink, err := createSinkBase(cfg)
	if err != nil {
		t.Fatalf("createSinkBase: %v", err)
	}
	msg := message.AcquireMessage()
	msg.SetID("ord-1")
	msg.SetData("token", "tok-1")
	msg.SetData("user", "u-7")
	if err := sink.Write(context.Background(), msg); err != nil {
		t.Fatalf("Write: %v", err)
	}
	got := <-received
	for key, want := range map[string]any{
		"title": "Order ord-1", "body": "Shipped", "imageUrl": "https://img.example.com/a.png",
		"sound": "default", "androidChannelId": "orders", "androidPriority": "high",
		"collapseKey": "order", "ttlSeconds": float64(3600), "recipientId": "u-7",
	} {
		if got[key] != want {
			t.Errorf("%s = %v, want %v", key, got[key], want)
		}
	}
	if d, _ := got["devices"].([]any); len(d) != 1 || d[0].(map[string]any)["platform"] != "PUSH_PLATFORM_IOS" {
		t.Errorf("devices = %v, want one ios token", got["devices"])
	}
	if data, _ := got["data"].(map[string]any); data["order"] != "ord-1" {
		t.Errorf("data = %v", got["data"])
	}
	if meta, _ := got["metadata"].(map[string]any); meta["src"] != "hermod" {
		t.Errorf("metadata = %v", got["metadata"])
	}
}

func TestCreateSink_PanmailWhatsAppFromTheFormKeys(t *testing.T) {
	received := make(chan map[string]any, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/panmail.v1.WhatsAppService/SendWhatsApp" {
			t.Errorf("posted to %s, want SendWhatsApp", r.URL.Path)
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		received <- body
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"message":{"id":"wa-1"}}`))
	}))
	t.Cleanup(srv.Close)

	cfg := SinkConfig{ID: "wa-1", Type: "panmail", Config: hermod.StringMap{
		"channel":                  "whatsapp",
		"base_url":                 srv.URL,
		"api_key":                  "key-123",
		"provider_id":              "wa-number-1",
		"whatsapp_template_id":     "receipt",
		"whatsapp_language":        "id",
		"whatsapp_to":              "{{.phone}}",
		"whatsapp_name":            "{{.name}}",
		"whatsapp_values":          "{{.name}}\n{{.total}}",
		"whatsapp_mode":            "direct",
		"whatsapp_send_name":       "receipts",
		"whatsapp_header_format":   "DOCUMENT",
		"whatsapp_header_url":      "https://files.example.com/{{.id}}.pdf",
		"whatsapp_header_filename": "{{.id}}.pdf",
		"whatsapp_buttons_json":    `[{"index":"0","type":"url","value":"{{.id}}"}]`,
	}}
	sink, err := createSinkBase(cfg)
	if err != nil {
		t.Fatalf("createSinkBase: %v", err)
	}
	msg := message.AcquireMessage()
	msg.SetID("ord-1")
	msg.SetData("phone", "6281234")
	msg.SetData("name", "Ada")
	msg.SetData("total", "42")
	if err := sink.Write(context.Background(), msg); err != nil {
		t.Fatalf("Write: %v", err)
	}
	got := <-received
	for key, want := range map[string]any{
		"templateId": "receipt", "language": "id", "name": "receipts",
		"mode": "WHATS_APP_SEND_MODE_DIRECT", "headerFormat": "DOCUMENT",
	} {
		if got[key] != want {
			t.Errorf("%s = %v, want %v", key, got[key], want)
		}
	}
	r := got["recipients"].([]any)[0].(map[string]any)
	if r["number"] != "6281234" || r["name"] != "Ada" {
		t.Errorf("recipient = %v", r)
	}
	if v := r["values"].([]any); len(v) != 2 || v[0] != "Ada" || v[1] != "42" {
		t.Errorf("values = %v, want one per line of whatsapp_values", v)
	}
	if h, _ := got["headerParams"].([]any); len(h) != 2 {
		t.Errorf("headerParams = %v, want url and filename", got["headerParams"])
	}
	if b, _ := got["buttons"].([]any); len(b) != 1 {
		t.Errorf("buttons = %v", got["buttons"])
	}
}

func TestCreateSink_PanmailTelegramFromTheFormKeys(t *testing.T) {
	received := make(chan map[string]any, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/panmail.v1.TelegramService/SendTelegram" {
			t.Errorf("posted to %s, want SendTelegram", r.URL.Path)
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		received <- body
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"message":{"id":"tg-1"}}`))
	}))
	t.Cleanup(srv.Close)

	cfg := SinkConfig{ID: "tg-1", Type: "panmail", Config: hermod.StringMap{
		"channel":                       "telegram",
		"base_url":                      srv.URL,
		"api_key":                       "key-123",
		"provider_id":                   "bot-1",
		"telegram_chat_ids":             "{{.chat}}, @shop",
		"telegram_chat_name":            "{{.name}}",
		"telegram_type":                 "photo",
		"telegram_text":                 "Order {{.id}}",
		"telegram_parse_mode":           "html",
		"telegram_media_url":            "https://files.example.com/{{.id}}.png",
		"telegram_buttons_json":         `[[{"text":"Track","url":"https://shop.example.com/{{.id}}"}]]`,
		"telegram_silent":               "true",
		"telegram_protect_content":      "true",
		"telegram_disable_link_preview": "true",
		"telegram_send_name":            "receipts",
	}}
	sink, err := createSinkBase(cfg)
	if err != nil {
		t.Fatalf("createSinkBase: %v", err)
	}
	msg := message.AcquireMessage()
	msg.SetID("ord-1")
	msg.SetData("chat", "1001")
	msg.SetData("name", "Ada")
	if err := sink.Write(context.Background(), msg); err != nil {
		t.Fatalf("Write: %v", err)
	}
	got := <-received
	if got["botId"] != "bot-1" || got["name"] != "receipts" {
		t.Errorf("botId, name = %v, %v", got["botId"], got["name"])
	}
	if r := got["recipients"].([]any); len(r) != 2 || r[0].(map[string]any)["chatId"] != "1001" ||
		r[0].(map[string]any)["name"] != "Ada" {
		t.Errorf("recipients = %v, want 1001 named Ada and @shop", r)
	}
	content := got["content"].(map[string]any)
	for key, want := range map[string]any{
		"type": "TELEGRAM_MEDIA_TYPE_PHOTO", "text": "Order ord-1", "parseMode": "TELEGRAM_PARSE_MODE_HTML",
		"mediaUrl": "https://files.example.com/ord-1.png",
		"silent":   true, "protectContent": true,
	} {
		if content[key] != want {
			t.Errorf("content.%s = %v, want %v", key, content[key], want)
		}
	}
	// A photo has no link preview. panmail-sdk v0.1.6 refuses the setting on a
	// file send, and passing it on made every photo send fail before it left.
	if _, ok := content["disableLinkPreview"]; ok {
		t.Errorf("a photo send carries disableLinkPreview %v; the SDK refuses it", content["disableLinkPreview"])
	}
	if b, _ := content["buttons"].([]any); len(b) != 1 {
		t.Errorf("buttons = %v, want one row", content["buttons"])
	}
}

// A ttl the parser cannot read is refused, not read as zero — zero would mean
// "the provider's default", which is not what was typed.
func TestCreateSink_PanmailPushRefusesAnUnreadableTTL(t *testing.T) {
	cfg := SinkConfig{ID: "push-1", Type: "panmail", Config: hermod.StringMap{
		"channel": "push", "base_url": "https://mail.example.com", "api_key": "k",
		"provider_id": "fcm-1", "push_topic": "news", "push_title": "Hi", "push_ttl": "an hour",
	}}
	if _, err := createSinkBase(cfg); err == nil || !strings.Contains(err.Error(), "ttl") {
		t.Fatalf("createSinkBase = %v, want the ttl refused", err)
	}
}

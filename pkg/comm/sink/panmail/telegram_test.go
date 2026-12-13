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
	"net/http"
	"strings"
	"testing"
)

const sendTelegramPath = "/panmail.v1.TelegramService/SendTelegram"

func telegramAccepted(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"message":{"id":"tg-1","botId":"bot-1","deliveries":[` +
		`{"id":"d1","chatId":"1001","outcome":"TELEGRAM_OUTCOME_QUEUED"},` +
		`{"id":"d2","chatId":"@shop","outcome":"TELEGRAM_OUTCOME_FAILED","failure":"TELEGRAM_FAILURE_BLOCKED",` +
		`"telegramMessageId":"77","errorMessage":"bot was blocked"}]}}`))
}

func telegramConfig(url string) Config {
	return Config{
		Channel:    ChannelTelegram,
		BaseURL:    url,
		APIKey:     "key-123",
		ProviderID: "bot-1",
		Telegram: TelegramConfig{
			ChatIDs:  []string{"{{.chat}}"},
			ChatName: "{{.name}}",
			Text:     "Order {{.id}}: {{.total}}",
		},
	}
}

func telegramMessage() *mockMessage {
	msg := channelMessage()
	msg.data["chat"] = "1001, @shop"
	return msg
}

func TestNew_TelegramNamesTheMissingSetting(t *testing.T) {
	for _, tc := range []struct {
		name  string
		mutex func(*Config)
		want  string
	}{
		{"no bot", func(c *Config) { c.ProviderID = "" }, "provider id"},
		{"no chats", func(c *Config) { c.Telegram.ChatIDs = []string{" "} }, "chat"},
		{"no text", func(c *Config) { c.Telegram.Text = "" }, "text"},
		{"file without media", func(c *Config) { c.Telegram.Type = "photo" }, "media"},
		{"file with both", func(c *Config) {
			c.Telegram.Type = "photo"
			c.Telegram.MediaURL = "https://x/a.png"
			c.Telegram.MediaID = "m1"
		}, "media"},
		{"bad type", func(c *Config) { c.Telegram.Type = "sticker" }, "type"},
		{"bad parse mode", func(c *Config) { c.Telegram.ParseMode = "rtf" }, "parse mode"},
		{"bad buttons", func(c *Config) { c.Telegram.ButtonsJSON = `{"x"` }, "buttons"},
		{"button template", func(c *Config) { c.Telegram.ButtonsJSON = `[[{"text":"{{.t","url":"u"}]]` }, "button"},
		{"text template", func(c *Config) { c.Telegram.Text = "{{.x" }, "text"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := telegramConfig("http://127.0.0.1:1")
			tc.mutex(&cfg)
			_, err := New(cfg, nil)
			if err == nil {
				t.Fatalf("New succeeded with %s", tc.name)
			}
			if !strings.Contains(strings.ToLower(err.Error()), tc.want) {
				t.Fatalf("error %q does not mention %q", err, tc.want)
			}
		})
	}
}

func TestWrite_TelegramRendersTheMessageIntoASend(t *testing.T) {
	srv, received := channelGateway(t, sendTelegramPath, telegramAccepted)
	cfg := telegramConfig(srv.URL)
	cfg.Telegram.ParseMode = "html"
	cfg.Telegram.SendName = "receipt {{.id}}"
	cfg.Telegram.Silent = true
	cfg.Telegram.ProtectContent = true
	cfg.Telegram.DisableLinkPreview = true
	cfg.Telegram.ButtonsJSON = `[[{"text":"Track","url":"https://shop.example.com/{{.id}}"},` +
		`{"text":"Done","callback_data":"done:{{.id}}"}],[{"text":"Coupon","url":"{{.coupon}}"}]]`
	sink, err := New(cfg, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	receipt, err := sink.Send(context.Background(), telegramMessage())
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	sent := (*received)[0]
	if sent["botId"] != "bot-1" || sent["name"] != "receipt ord-1" {
		t.Errorf("botId, name = %v, %v; want bot-1 and the rendered name", sent["botId"], sent["name"])
	}
	if key, _ := sent["idempotencyKey"].(string); key == "" || strings.HasPrefix(key, "auto:") {
		t.Errorf("idempotencyKey = %q, want a key the gateway takes", key)
	}
	recipients, _ := sent["recipients"].([]any)
	if len(recipients) != 2 {
		t.Fatalf("recipients = %v, want the two chats split on the comma", sent["recipients"])
	}
	first := recipients[0].(map[string]any)
	if first["chatId"] != "1001" || first["name"] != "Ada" {
		t.Errorf("recipient = %v, want chat 1001 named Ada", first)
	}
	if second := recipients[1].(map[string]any); second["chatId"] != "@shop" {
		t.Errorf("recipient = %v, want @shop", second)
	}
	content, _ := sent["content"].(map[string]any)
	for key, want := range map[string]any{
		"type": "TELEGRAM_MEDIA_TYPE_TEXT", "text": "Order ord-1: 42.00", "parseMode": "TELEGRAM_PARSE_MODE_HTML",
		"silent": true, "protectContent": true, "disableLinkPreview": true,
	} {
		if content[key] != want {
			t.Errorf("content.%s = %v, want %v", key, content[key], want)
		}
	}
	rows, _ := content["buttons"].([]any)
	if len(rows) != 1 {
		t.Fatalf("button rows = %v, want one: the row whose only button rendered empty is left out", content["buttons"])
	}
	buttons := rows[0].(map[string]any)["buttons"].([]any)
	if len(buttons) != 2 || buttons[0].(map[string]any)["url"] != "https://shop.example.com/ord-1" ||
		buttons[1].(map[string]any)["callbackData"] != "done:ord-1" {
		t.Errorf("buttons = %v, want the rendered url and callback buttons", buttons)
	}

	if receipt.Channel != ChannelTelegram || receipt.MessageID != "tg-1" {
		t.Errorf("receipt = %+v, want the telegram message id", receipt)
	}
	if len(receipt.Deliveries) != 2 {
		t.Fatalf("deliveries = %+v, want two", receipt.Deliveries)
	}
	failed := receipt.Deliveries[1]
	if failed.Target != "@shop" || failed.Outcome != "TELEGRAM_OUTCOME_FAILED" ||
		failed.ErrorCode != "TELEGRAM_FAILURE_BLOCKED" || failed.ErrorMessage != "bot was blocked" ||
		failed.ProviderMessageID != "77" {
		t.Errorf("delivery = %+v, want the chat, outcome, failure, message and Telegram's message id", failed)
	}
	if got := receipt.Fields()["deliveries"].([]any)[1].(map[string]any)["provider_message_id"]; got != "77" {
		t.Errorf("fields provider_message_id = %v, want 77 for a downstream sink", got)
	}
}

// The media type and parse mode can follow the row, like the WhatsApp header
// format; a file row sends its media url, and a type the row renders that
// Telegram does not have is refused before anything goes out.
func TestWrite_TelegramTypeFollowsTheRow(t *testing.T) {
	srv, received := channelGateway(t, sendTelegramPath, telegramAccepted)
	cfg := telegramConfig(srv.URL)
	cfg.Telegram.Type = "{{.kind}}"
	cfg.Telegram.MediaURL = "{{.file}}"
	sink, err := New(cfg, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	msg := telegramMessage()
	msg.data["kind"] = "Document"
	msg.data["file"] = "https://files.example.com/ord-1.pdf"
	if err := sink.Write(context.Background(), msg); err != nil {
		t.Fatalf("Write: %v", err)
	}
	content := (*received)[0]["content"].(map[string]any)
	if content["type"] != "TELEGRAM_MEDIA_TYPE_DOCUMENT" || content["mediaUrl"] != "https://files.example.com/ord-1.pdf" {
		t.Errorf("content = %v, want a document with the rendered url", content)
	}

	bad := telegramMessage()
	bad.id = "ord-2"
	bad.data["kind"] = "sticker"
	err = sink.Write(context.Background(), bad)
	if err == nil || !strings.Contains(err.Error(), "type") {
		t.Fatalf("Write error = %v, want one naming the type", err)
	}
	if len(*received) != 1 {
		t.Errorf("sent %d requests, want only the first", len(*received))
	}
}

// The gateway refuses a Telegram key that starts with "auto:" — it keeps that
// prefix for its own — and the refusal would be the same on every retry. A
// key template that renders one is sent as a stable digest instead.
func TestTelegramGatewayKey_DigestsAReservedKey(t *testing.T) {
	out := telegramOut{}
	if got, ok := out.gatewayKey("order-1"); !ok || got != "order-1" {
		t.Errorf("gatewayKey(order-1) = %q, %v; want it forwarded as is", got, ok)
	}
	got, ok := out.gatewayKey("auto:order-1")
	if !ok || strings.HasPrefix(got, "auto:") || !strings.HasPrefix(got, "panmail-telegram:") {
		t.Errorf("gatewayKey(auto:order-1) = %q, %v; want a digest", got, ok)
	}
	if again, _ := out.gatewayKey("auto:order-1"); again != got {
		t.Errorf("digest changed between calls: %q then %q", got, again)
	}
}

func TestParseChannel_ReadsTelegram(t *testing.T) {
	if got, err := parseChannel(" Telegram "); err != nil || got != ChannelTelegram {
		t.Fatalf("parseChannel = %q, %v; want telegram", got, err)
	}
}

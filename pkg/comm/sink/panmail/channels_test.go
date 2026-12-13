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
	"encoding/json"
	"fmt"
	"hash/fnv"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// channelGateway stands in for one panmail procedure other than the mail send.
// It records each request body and answers with respond.
func channelGateway(t *testing.T, procedure string, respond func(w http.ResponseWriter)) (*httptest.Server, *[]map[string]any) {
	t.Helper()
	var mu sync.Mutex
	received := make([]map[string]any, 0, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != procedure {
			t.Errorf("posted to %s, want %s", r.URL.Path, procedure)
		}
		var decoded map[string]any
		if err := json.NewDecoder(r.Body).Decode(&decoded); err == nil {
			mu.Lock()
			received = append(received, decoded)
			mu.Unlock()
		}
		respond(w)
	}))
	t.Cleanup(srv.Close)
	return srv, &received
}

const (
	sendPushPath     = "/panmail.v1.PushService/SendPush"
	sendWhatsAppPath = "/panmail.v1.WhatsAppService/SendWhatsApp"
)

func pushAccepted(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"messageId":"push-1","deliveries":[{"id":"d1","outcome":"PUSH_OUTCOME_QUEUED"}]}`))
}

func whatsAppAccepted(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"message":{"id":"wa-1","mode":"WHATS_APP_SEND_MODE_DIRECT"}}`))
}

func pushConfig(url string) Config {
	return Config{
		Channel:    ChannelPush,
		BaseURL:    url,
		APIKey:     "key-123",
		ProviderID: "fcm-1",
		Push: PushConfig{
			Tokens:   []string{"{{.token}}"},
			Platform: "android",
			Title:    "Order {{.id}}",
			Body:     "Thanks, {{.name}}",
			DataJSON: `{"order":"{{.id}}","total":"{{.total}}"}`,
			TTL:      "1m",
		},
	}
}

func whatsAppConfig(url string) Config {
	return Config{
		Channel:    ChannelWhatsApp,
		BaseURL:    url,
		APIKey:     "key-123",
		ProviderID: "wa-number-1",
		WhatsApp: WhatsAppConfig{
			TemplateID: "tmpl-receipt",
			Language:   "id",
			To:         []string{"{{.phone}}"},
			Name:       "{{.name}}",
			Values:     []string{"{{.name}}", "{{.total}}"},
		},
	}
}

func channelMessage() *mockMessage {
	return &mockMessage{
		id: "ord-1",
		data: map[string]any{
			"name":  "Ada",
			"total": "42.00",
			"token": "tok-abc",
			"phone": "+62 812-3456-7890",
		},
	}
}

func TestNew_RefusesAnUnknownChannel(t *testing.T) {
	cfg := baseConfig("http://127.0.0.1:1")
	cfg.Channel = "sms"
	if _, err := New(cfg, nil); err == nil || !strings.Contains(err.Error(), "channel") {
		t.Fatalf("New(channel=sms) = %v, want a refusal naming the channel", err)
	}
}

// An empty channel is email, so every sink saved before channels existed keeps
// sending what it always sent.
func TestNew_AnEmptyChannelIsEmail(t *testing.T) {
	srv, received := gateway(t, accepted)
	cfg := baseConfig(srv.URL)
	cfg.Channel = ""
	sink, err := New(cfg, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := sink.Write(context.Background(), testMessage()); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if len(*received) != 1 {
		t.Fatalf("gateway saw %d mail sends, want 1", len(*received))
	}
}

func TestNew_PushNamesTheMissingSetting(t *testing.T) {
	for _, tc := range []struct {
		name  string
		mutex func(*Config)
		want  string
	}{
		{"no provider", func(c *Config) { c.ProviderID = "" }, "provider id"},
		{"no target", func(c *Config) { c.Push.Tokens = nil }, "exactly one"},
		{"two targets", func(c *Config) { c.Push.Topic = "news" }, "exactly one"},
		{"nothing to show", func(c *Config) { c.Push.Title = ""; c.Push.Body = ""; c.Push.DataJSON = "" }, "title, a body or data"},
		{"bad platform", func(c *Config) { c.Push.Platform = "symbian" }, "platform"},
		{"bad priority", func(c *Config) { c.Push.AndroidPriority = "urgent" }, "priority"},
		{"fractional ttl", func(c *Config) { c.Push.TTL = "1500ms" }, "whole seconds"},
		{"unreadable ttl", func(c *Config) { c.Push.TTL = "soon" }, "ttl"},
		{"platform template", func(c *Config) { c.Push.Platform = "{{.p" }, "platform"},
		{"broken data template", func(c *Config) { c.Push.DataJSON = `{"a":"{{.x"}` }, "data"},
		{"data not json", func(c *Config) { c.Push.DataJSON = `{"a":` }, "data"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := pushConfig("http://127.0.0.1:1")
			tc.mutex(&cfg)
			_, err := New(cfg, nil)
			if err == nil {
				t.Fatalf("New succeeded with %s", tc.name)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not mention %q", err, tc.want)
			}
		})
	}
}

// A push sink needs no from address or mail recipient: those are email's.
func TestNew_PushNeedsNoMailFields(t *testing.T) {
	if _, err := New(pushConfig("http://127.0.0.1:1"), nil); err != nil {
		t.Fatalf("New: %v", err)
	}
}

func TestWrite_PushRendersTheMessageIntoASendPush(t *testing.T) {
	srv, received := channelGateway(t, sendPushPath, pushAccepted)
	sink, err := New(pushConfig(srv.URL), nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := sink.Write(context.Background(), channelMessage()); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if len(*received) != 1 {
		t.Fatalf("gateway saw %d pushes, want 1", len(*received))
	}
	sent := (*received)[0]
	for key, want := range map[string]string{
		"providerId": "fcm-1",
		"title":      "Order ord-1",
		"body":       "Thanks, Ada",
	} {
		if got, _ := sent[key].(string); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	devices, _ := sent["devices"].([]any)
	if len(devices) != 1 {
		t.Fatalf("devices = %v, want the one rendered token", sent["devices"])
	}
	device, _ := devices[0].(map[string]any)
	if device["token"] != "tok-abc" || device["platform"] != "PUSH_PLATFORM_ANDROID" {
		t.Errorf("device = %v, want tok-abc on android", device)
	}
	data, _ := sent["data"].(map[string]any)
	if data["order"] != "ord-1" || data["total"] != "42.00" {
		t.Errorf("data = %v, want the rendered data json", data)
	}
	if ttl, _ := sent["ttlSeconds"].(float64); ttl != 60 {
		t.Errorf("ttlSeconds = %v, want 60", sent["ttlSeconds"])
	}
	if key, _ := sent["idempotencyKey"].(string); key == "" {
		t.Error("the push carried no idempotency key; the gateway refuses a push without one")
	}
	if got := sink.LastMessageID(); got != "push-1" {
		t.Errorf("LastMessageID = %q, want push-1", got)
	}
}

// The token is how the push is addressed, and a registration token is a
// capability: it must not ride along in the data to every device.
func TestWrite_PushSplitsSeveralTokensAndTargetsATopic(t *testing.T) {
	srv, received := channelGateway(t, sendPushPath, pushAccepted)
	cfg := pushConfig(srv.URL)
	cfg.Push.Tokens = []string{"{{.tokens}}"}
	sink, err := New(cfg, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	msg := channelMessage()
	msg.data["tokens"] = "a, b ,c"
	if err := sink.Write(context.Background(), msg); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if devices, _ := (*received)[0]["devices"].([]any); len(devices) != 3 {
		t.Errorf("devices = %v, want three split from one rendered field", devices)
	}

	cfg = pushConfig(srv.URL)
	cfg.Push.Tokens = nil
	cfg.Push.Topic = "orders-{{.name}}"
	sink, err = New(cfg, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := sink.Write(context.Background(), channelMessage()); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if got := (*received)[1]["topic"]; got != "orders-Ada" {
		t.Errorf("topic = %v, want orders-Ada", got)
	}
}

func TestWrite_PushRefusesATargetThatRendersEmpty(t *testing.T) {
	srv, received := channelGateway(t, sendPushPath, pushAccepted)
	cfg := pushConfig(srv.URL)
	cfg.Push.Tokens = []string{"{{index . \"missing\"}}"}
	sink, err := New(cfg, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := sink.Write(context.Background(), channelMessage()); err == nil {
		t.Fatal("a push with no device after rendering was sent")
	}
	if len(*received) != 0 {
		t.Errorf("gateway saw %d pushes, want none", len(*received))
	}
}

// The data is parsed as JSON when the sink is built, and each value rendered on
// its own, so a row value holding a quote cannot break the JSON around it. An
// array is therefore refused at save, not on the first message.
func TestNew_PushRefusesDataThatIsNotAnObject(t *testing.T) {
	cfg := pushConfig("http://127.0.0.1:1")
	cfg.Push.DataJSON = `["{{.id}}"]`
	if _, err := New(cfg, nil); err == nil || !strings.Contains(err.Error(), "data") {
		t.Fatalf("New = %v, want a refusal of the data", err)
	}
}

func TestWrite_PushDataSurvivesAQuoteInTheRow(t *testing.T) {
	srv, received := channelGateway(t, sendPushPath, pushAccepted)
	sink, err := New(pushConfig(srv.URL), nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	msg := channelMessage()
	msg.data["total"] = `4"2`
	if err := sink.Write(context.Background(), msg); err != nil {
		t.Fatalf("Write: %v", err)
	}
	data, _ := (*received)[0]["data"].(map[string]any)
	if data["total"] != `4"2` {
		t.Errorf("data = %v, want the quote carried through", data)
	}
}

// The gateway requires a key on every push and answers a repeat with the
// first push. So the key must be the same for the same message, every time:
// that is what makes the retry after an unknown outcome safe even with
// Hermod's own duplicate suppression off.
func TestWrite_PushKeyIsStableAcrossRetries(t *testing.T) {
	srv, received := channelGateway(t, sendPushPath, pushAccepted)
	sink, err := New(pushConfig(srv.URL), nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	for range 2 {
		if err := sink.Write(context.Background(), channelMessage()); err != nil {
			t.Fatalf("Write: %v", err)
		}
	}
	first, _ := (*received)[0]["idempotencyKey"].(string)
	second, _ := (*received)[1]["idempotencyKey"].(string)
	if first == "" || first != second {
		t.Fatalf("keys %q and %q: a retry must carry the key of the first push", first, second)
	}
	if len(first) > 200 {
		t.Errorf("key is %d bytes; the gateway takes at most 200", len(first))
	}
}

func TestWrite_PushUnknownOutcomeWithoutAStoreSaysTheRetryIsSafe(t *testing.T) {
	srv, _ := channelGateway(t, sendPushPath, func(http.ResponseWriter) { panic(http.ErrAbortHandler) })
	srv.Config.ErrorLog = nil
	sink, err := New(pushConfig(srv.URL), nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	err = sink.Write(context.Background(), channelMessage())
	if err == nil {
		t.Fatal("Write reported success for a push whose outcome is unknown")
	}
	if !strings.Contains(err.Error(), "same idempotency key") {
		t.Errorf("error %q does not say the retry carries the same key", err)
	}
}

func TestWrite_PushDuplicateIsReportedAsDeduplicated(t *testing.T) {
	srv, _ := channelGateway(t, sendPushPath, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"messageId":"push-1","duplicate":true}`))
	})
	sink, err := New(pushConfig(srv.URL), nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := sink.Write(context.Background(), channelMessage()); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if dedup, _ := sink.LastWriteIdempotent(); !dedup {
		t.Error("the gateway answered with an earlier push, and the sink did not report it as a duplicate")
	}
}

func TestWrite_PushStatedRefusalReleasesTheClaim(t *testing.T) {
	srv, _ := channelGateway(t, sendPushPath, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"code":"invalid_argument","message":"bad token"}`))
	})
	store := newMemStore()
	sink, err := New(pushConfig(srv.URL), nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	sink.EnableIdempotency(true)
	sink.SetIdempotencyStore(store)
	if err := sink.Write(context.Background(), channelMessage()); err == nil {
		t.Fatal("Write succeeded on a refusal")
	}
	if len(store.released) != 1 {
		t.Errorf("released = %v, want the claim given back after a stated refusal", store.released)
	}
}

// The pickers take a variable as well as a fixed choice, so one sink can send
// to Android and iOS devices, urgent and routine pushes, from the row. A plain
// number of seconds is a TTL too, since that is how a row usually holds one.
func TestWrite_PushChoicesFollowTheRow(t *testing.T) {
	srv, received := channelGateway(t, sendPushPath, pushAccepted)
	cfg := pushConfig(srv.URL)
	cfg.Push.Platform = "{{.platform}}"
	cfg.Push.AndroidPriority = "{{.priority}}"
	cfg.Push.TTL = "{{.ttl}}"
	sink, err := New(cfg, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	msg := channelMessage()
	msg.data["platform"] = "iOS"
	msg.data["priority"] = "High"
	msg.data["ttl"] = "90"
	if err := sink.Write(context.Background(), msg); err != nil {
		t.Fatalf("Write: %v", err)
	}
	sent := (*received)[0]
	device := sent["devices"].([]any)[0].(map[string]any)
	if device["platform"] != "PUSH_PLATFORM_IOS" {
		t.Errorf("platform = %v, want the row's", device["platform"])
	}
	if sent["androidPriority"] != "high" {
		t.Errorf("androidPriority = %v, want high", sent["androidPriority"])
	}
	if sent["ttlSeconds"] != "90" && sent["ttlSeconds"] != float64(90) {
		t.Errorf("ttlSeconds = %v, want 90", sent["ttlSeconds"])
	}
}

// A choice the row renders that the gateway would refuse is refused here,
// before anything is sent, naming the field.
func TestWrite_PushRefusesAnUnknownRenderedChoice(t *testing.T) {
	for _, tc := range []struct{ field, value, want string }{
		{"platform", "symbian", "platform"},
		{"priority", "urgent", "priority"},
		{"ttl", "1.5s", "whole seconds"},
	} {
		t.Run(tc.field, func(t *testing.T) {
			srv, received := channelGateway(t, sendPushPath, pushAccepted)
			cfg := pushConfig(srv.URL)
			cfg.Push.Platform = "{{.platform}}"
			cfg.Push.AndroidPriority = "{{.priority}}"
			cfg.Push.TTL = "{{.ttl}}"
			sink, err := New(cfg, nil)
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			msg := channelMessage()
			msg.data[tc.field] = tc.value
			err = sink.Write(context.Background(), msg)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Write error = %v, want one naming %s", err, tc.want)
			}
			if len(*received) != 0 {
				t.Errorf("sent %d requests, want none", len(*received))
			}
		})
	}
}

// The mode follows the row too.
func TestWrite_WhatsAppModeFollowsTheRow(t *testing.T) {
	srv, received := channelGateway(t, sendWhatsAppPath, whatsAppAccepted)
	cfg := whatsAppConfig(srv.URL)
	cfg.WhatsApp.Mode = "{{.mode}}"
	sink, err := New(cfg, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	msg := channelMessage()
	msg.data["mode"] = "Bulk"
	if err := sink.Write(context.Background(), msg); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if got := (*received)[0]["mode"]; got != "WHATS_APP_SEND_MODE_BULK" {
		t.Errorf("mode = %v, want bulk", got)
	}
}

func TestNew_WhatsAppNamesTheMissingSetting(t *testing.T) {
	for _, tc := range []struct {
		name  string
		mutex func(*Config)
		want  string
	}{
		{"no provider", func(c *Config) { c.ProviderID = "" }, "provider id"},
		{"no template", func(c *Config) { c.WhatsApp.TemplateID = "" }, "template id"},
		{"no recipients", func(c *Config) { c.WhatsApp.To = nil }, "number"},
		{"bad mode", func(c *Config) { c.WhatsApp.Mode = "blast" }, "mode"},
		{"bad buttons", func(c *Config) { c.WhatsApp.ButtonsJSON = `{"x"` }, "buttons"},
		{"bad header format", func(c *Config) { c.WhatsApp.HeaderFormat = "AUDIO" }, "header format"},
		{"header format template", func(c *Config) { c.WhatsApp.HeaderFormat = "{{.x" }, "header format"},
		{"button type template", func(c *Config) { c.WhatsApp.ButtonsJSON = `[{"index":"0","type":"{{.t","value":"v"}]` }, "button 1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := whatsAppConfig("http://127.0.0.1:1")
			tc.mutex(&cfg)
			_, err := New(cfg, nil)
			if err == nil {
				t.Fatalf("New succeeded with %s", tc.name)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not mention %q", err, tc.want)
			}
		})
	}
}

func TestWrite_WhatsAppRendersTheMessageIntoASend(t *testing.T) {
	srv, received := channelGateway(t, sendWhatsAppPath, whatsAppAccepted)
	cfg := whatsAppConfig(srv.URL)
	cfg.WhatsApp.Mode = "bulk"
	cfg.WhatsApp.HeaderFormat = "DOCUMENT"
	cfg.WhatsApp.HeaderParams = map[string]string{"url": "https://files.example.com/{{.id}}.pdf", "filename": "{{.id}}.pdf"}
	cfg.WhatsApp.ButtonsJSON = `[{"index":"0","type":"url","value":"{{.id}}"}]`
	sink, err := New(cfg, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := sink.Write(context.Background(), channelMessage()); err != nil {
		t.Fatalf("Write: %v", err)
	}
	sent := (*received)[0]
	for key, want := range map[string]string{
		"providerId":   "wa-number-1",
		"templateId":   "tmpl-receipt",
		"language":     "id",
		"mode":         "WHATS_APP_SEND_MODE_BULK",
		"headerFormat": "DOCUMENT",
	} {
		if got, _ := sent[key].(string); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	recipients, _ := sent["recipients"].([]any)
	if len(recipients) != 1 {
		t.Fatalf("recipients = %v, want one", sent["recipients"])
	}
	r, _ := recipients[0].(map[string]any)
	if r["number"] != "+62 812-3456-7890" || r["name"] != "Ada" {
		t.Errorf("recipient = %v, want the rendered number and name", r)
	}
	values, _ := r["values"].([]any)
	if len(values) != 2 || values[0] != "Ada" || values[1] != "42.00" {
		t.Errorf("values = %v, want [Ada 42.00] in order", values)
	}
	headers, _ := sent["headerParams"].([]any)
	if len(headers) != 2 {
		t.Errorf("headerParams = %v, want url and filename", sent["headerParams"])
	}
	buttons, _ := sent["buttons"].([]any)
	if len(buttons) != 1 || buttons[0].(map[string]any)["value"] != "ord-1" {
		t.Errorf("buttons = %v, want one rendered button", sent["buttons"])
	}
	if key, _ := sent["idempotencyKey"].(string); key == "" {
		t.Error("the send carried no idempotency key")
	}
	if got := sink.LastMessageID(); got != "wa-1" {
		t.Errorf("LastMessageID = %q, want wa-1", got)
	}
}

// A sink whose template id is a variable sends different templates, and those
// have different headers and buttons. The header format and each button's
// index and type therefore follow the row too, and a button whose value
// renders empty is left out, so one list of buttons can serve every template:
// it used to be sent with an empty value, which the gateway refuses for good.
func TestWrite_WhatsAppHeaderFormatAndButtonsFollowTheRow(t *testing.T) {
	srv, received := channelGateway(t, sendWhatsAppPath, whatsAppAccepted)
	cfg := whatsAppConfig(srv.URL)
	cfg.WhatsApp.HeaderFormat = "{{.header}}"
	cfg.WhatsApp.HeaderParams = map[string]string{"url": "https://files.example.com/{{.id}}.pdf"}
	cfg.WhatsApp.ButtonsJSON = `[{"index":"{{.btn_index}}","type":"{{.btn_type}}","value":"{{.id}}"},` +
		`{"index":"1","type":"quick_reply","value":"{{.coupon}}"}]`
	sink, err := New(cfg, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	msg := channelMessage()
	msg.data["header"] = " document "
	msg.data["btn_index"] = "0"
	msg.data["btn_type"] = "url"
	if err := sink.Write(context.Background(), msg); err != nil {
		t.Fatalf("Write: %v", err)
	}
	sent := (*received)[0]
	if got := sent["headerFormat"]; got != "DOCUMENT" {
		t.Errorf("headerFormat = %v, want the row's, upper-cased", got)
	}
	buttons, _ := sent["buttons"].([]any)
	if len(buttons) != 1 {
		t.Fatalf("buttons = %v, want only the button whose value rendered", sent["buttons"])
	}
	b := buttons[0].(map[string]any)
	if b["index"] != "0" || b["type"] != "url" || b["value"] != "ord-1" {
		t.Errorf("button = %v, want index 0, type url, value ord-1", b)
	}
}

// A row with no header format sends no header values either: the template it
// picked has no header to put them in.
func TestWrite_WhatsAppEmptyHeaderFormatSendsNoHeader(t *testing.T) {
	srv, received := channelGateway(t, sendWhatsAppPath, whatsAppAccepted)
	cfg := whatsAppConfig(srv.URL)
	cfg.WhatsApp.HeaderFormat = "{{.header}}"
	cfg.WhatsApp.HeaderParams = map[string]string{"url": "https://files.example.com/{{.id}}.pdf"}
	sink, err := New(cfg, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := sink.Write(context.Background(), channelMessage()); err != nil {
		t.Fatalf("Write: %v", err)
	}
	sent := (*received)[0]
	if got, ok := sent["headerFormat"]; ok && got != "" {
		t.Errorf("headerFormat = %v, want none", got)
	}
	if got, ok := sent["headerParams"]; ok && len(got.([]any)) != 0 {
		t.Errorf("headerParams = %v, want none", got)
	}
}

// A header format a row renders that the gateway does not know is refused
// before anything is sent, naming the field.
func TestWrite_WhatsAppRefusesAnUnknownRenderedHeaderFormat(t *testing.T) {
	srv, received := channelGateway(t, sendWhatsAppPath, whatsAppAccepted)
	cfg := whatsAppConfig(srv.URL)
	cfg.WhatsApp.HeaderFormat = "{{.header}}"
	sink, err := New(cfg, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	msg := channelMessage()
	msg.data["header"] = "audio"
	err = sink.Write(context.Background(), msg)
	if err == nil || !strings.Contains(err.Error(), "header format") {
		t.Fatalf("Write error = %v, want one naming the header format", err)
	}
	if len(*received) != 0 {
		t.Errorf("sent %d requests, want none", len(*received))
	}
}

// WhatsApp refuses a template value holding a line break, a tab or a run of
// spaces, and the refusal is permanent: a retry sends the same value. A row's
// multi-line address would therefore dead-letter every time. The sink folds
// the whitespace instead, which changes nothing a reader of the message sees.
func TestWrite_WhatsAppFoldsWhitespaceInValues(t *testing.T) {
	srv, received := channelGateway(t, sendWhatsAppPath, whatsAppAccepted)
	sink, err := New(whatsAppConfig(srv.URL), nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	msg := channelMessage()
	msg.data["name"] = "Ada\n\tLovelace     Byron"
	if err := sink.Write(context.Background(), msg); err != nil {
		t.Fatalf("Write: %v", err)
	}
	r := (*received)[0]["recipients"].([]any)[0].(map[string]any)
	if got := r["values"].([]any)[0]; got != "Ada Lovelace Byron" {
		t.Errorf("value = %q, want the whitespace folded", got)
	}
	if got := r["name"]; got != "Ada Lovelace Byron" {
		t.Errorf("name = %q, want one line", got)
	}
}

func TestWrite_WhatsAppSplitsSeveralNumbers(t *testing.T) {
	srv, received := channelGateway(t, sendWhatsAppPath, whatsAppAccepted)
	cfg := whatsAppConfig(srv.URL)
	cfg.WhatsApp.To = []string{"{{.phones}}"}
	sink, err := New(cfg, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	msg := channelMessage()
	msg.data["phones"] = "6281,6282"
	if err := sink.Write(context.Background(), msg); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if got := (*received)[0]["recipients"].([]any); len(got) != 2 {
		t.Errorf("recipients = %v, want two", got)
	}
}

// Metadata is echoed back in every webhook for the push or the send, which is
// how a delivery report finds its way back to the row that caused it.
func TestWrite_ChannelsCarryMetadata(t *testing.T) {
	srv, received := channelGateway(t, sendWhatsAppPath, whatsAppAccepted)
	cfg := whatsAppConfig(srv.URL)
	cfg.MetadataJSON = `{"order":"{{.id}}"}`
	sink, err := New(cfg, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := sink.Write(context.Background(), channelMessage()); err != nil {
		t.Fatalf("Write: %v", err)
	}
	meta, _ := (*received)[0]["metadata"].(map[string]any)
	if meta["order"] != "ord-1" {
		t.Errorf("metadata = %v, want order=ord-1", meta)
	}
}

// The email key must be byte-for-byte what it was before channels existed:
// every claim already in a store was written under it, and a key that changed
// would let each of those mails go out a second time. The expectation is the
// old derivation written out by hand.
func TestIdempotencyKey_EmailKeyIsUnchangedByChannels(t *testing.T) {
	sink, err := New(baseConfig("http://127.0.0.1:1"), nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	msg := testMessage()
	mail, err := sink.compose(msg)
	if err != nil {
		t.Fatalf("compose: %v", err)
	}
	got, err := sink.idempotencyKey(msg, emailOut{mail: mail})
	if err != nil {
		t.Fatalf("idempotencyKey: %v", err)
	}

	h := fnv.New128a()
	for _, part := range []string{
		msg.ID(), "noreply@example.com", "buyer@example.org",
		"Order ord-1 for Ada", "<p>Thanks, Ada — 42.00</p>", "", "",
	} {
		_, _ = h.Write([]byte(part))
		_, _ = h.Write([]byte{0})
	}
	if want := fmt.Sprintf("panmail:%x", h.Sum(nil)); got != want {
		t.Fatalf("email key = %q, want %q as derived before channels", got, want)
	}
}

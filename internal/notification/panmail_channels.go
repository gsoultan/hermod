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
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/gsoultan/hermod/pkg/infra/httpclient"
	sdk "github.com/gsoultan/panmail-sdk"
)

// maxAlertRunes bounds the message of a push or a WhatsApp alert. FCM caps a
// whole notification at 4 KB and WhatsApp a template value at about a
// thousand characters; an alert cut short still says what failed and where.
const maxAlertRunes = 900

// panmailPushConfigured reports whether push alerts have a gateway, a key, a
// provider and somewhere to push to.
func (ns NotificationSettings) panmailPushConfigured() bool {
	return ns.PanmailURL != "" && ns.PanmailAPIKey != "" && ns.PanmailPushProviderID != "" &&
		(ns.PanmailPushTopic != "" || ns.PanmailPushTokens != "")
}

// panmailWhatsAppConfigured reports whether WhatsApp alerts have a gateway, a
// key, a number to send from, a template and someone to send to.
func (ns NotificationSettings) panmailWhatsAppConfigured() bool {
	return ns.PanmailURL != "" && ns.PanmailAPIKey != "" && ns.PanmailWhatsAppProviderID != "" &&
		ns.PanmailWhatsAppTemplateID != "" && ns.PanmailWhatsAppTo != ""
}

// panmailResolver resolves settings one by one and keeps every failure, so a
// send reports all the references it could not read at once.
type panmailResolver struct {
	ctx     context.Context
	resolve Resolver
	errs    []error
}

func newPanmailResolver(ctx context.Context, resolve Resolver) *panmailResolver {
	if resolve == nil {
		resolve = envOnly
	}
	return &panmailResolver{ctx: ctx, resolve: resolve}
}

func (r *panmailResolver) get(name, value string) string {
	out, err := r.resolve(r.ctx, value)
	if err != nil {
		r.errs = append(r.errs, fmt.Errorf("panmail %s: %w", name, err))
	}
	return strings.TrimSpace(out)
}

// client builds the gateway client once every setting has resolved.
func (r *panmailResolver) client(ns NotificationSettings) (*sdk.Client, error) {
	baseURL := r.get("gateway url", ns.PanmailURL)
	apiKey := r.get("api key", ns.PanmailAPIKey)
	if len(r.errs) > 0 {
		return nil, errors.Join(r.errs...)
	}
	return sdk.New(baseURL, apiKey, sdk.WithTimeout(panmailTimeout), sdk.WithTransportRetries(1))
}

// alertKey is a fresh idempotency key for one alert.
//
// The gateway requires a key on every push and WhatsApp send and answers a
// repeat with the first send for a day, so a key derived from the alert's
// words would swallow the next identical alert. A random key still makes the
// transport retry inside one send safe: the retry carries the same key.
func alertKey() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return "hermod-alert-" + hex.EncodeToString(b[:])
}

// clip cuts s to at most n runes, marking the cut.
func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

// SendPanmailPush pushes an alert through the gateway's push provider, to the
// configured topic or device tokens. Every setting may hold {{secret.NAME}} or
// {{env.NAME}} references, resolved here.
func (ns NotificationSettings) SendPanmailPush(ctx context.Context, resolve Resolver, title, body string) error {
	if !ns.panmailPushConfigured() {
		return nil
	}
	r := newPanmailResolver(ctx, resolve)
	providerID := r.get("push provider", ns.PanmailPushProviderID)
	topic := r.get("push topic", ns.PanmailPushTopic)
	tokens := splitAddresses(r.get("push tokens", ns.PanmailPushTokens))
	client, err := r.client(ns)
	if err != nil {
		return err
	}

	push := sdk.Push{
		ProviderID:     providerID,
		IdempotencyKey: alertKey(),
		Title:          title,
		Body:           clip(body, maxAlertRunes),
	}
	// A topic wins over tokens: the gateway takes exactly one target.
	if topic != "" {
		push.Topic = topic
	} else {
		for _, token := range tokens {
			push.Devices = append(push.Devices, sdk.PushDevice{Token: token})
		}
	}
	if _, err := client.SendPush(ctx, push); err != nil {
		return httpclient.RedactURLError(err)
	}
	return nil
}

// SendPanmailWhatsApp sends an alert as the configured WhatsApp template, with
// the title as {{1}} and the message as {{2}}. WhatsApp refuses a value with a
// line break, so the message is folded onto one line.
func (ns NotificationSettings) SendPanmailWhatsApp(ctx context.Context, resolve Resolver, title, message string) error {
	if !ns.panmailWhatsAppConfigured() {
		return nil
	}
	r := newPanmailResolver(ctx, resolve)
	providerID := r.get("WhatsApp provider", ns.PanmailWhatsAppProviderID)
	templateID := r.get("WhatsApp template", ns.PanmailWhatsAppTemplateID)
	language := r.get("WhatsApp language", ns.PanmailWhatsAppLanguage)
	numbers := splitAddresses(r.get("WhatsApp numbers", ns.PanmailWhatsAppTo))
	client, err := r.client(ns)
	if err != nil {
		return err
	}
	if len(numbers) == 0 {
		return errors.New("panmail: no WhatsApp numbers")
	}

	values := []string{oneLine(title), clip(oneLine(message), maxAlertRunes)}
	send := sdk.WhatsApp{
		ProviderID:     providerID,
		TemplateID:     templateID,
		Language:       language,
		IdempotencyKey: alertKey(),
		Name:           "Hermod alert",
	}
	for _, number := range numbers {
		send.Recipients = append(send.Recipients, sdk.WhatsAppRecipient{Number: number, Values: values})
	}
	if _, err := client.SendWhatsApp(ctx, send); err != nil {
		return httpclient.RedactURLError(err)
	}
	return nil
}

// oneLine folds every run of whitespace into one space.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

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
	"strings"

	"github.com/gsoultan/hermod"
	sinkpanmail "github.com/gsoultan/hermod/pkg/comm/sink/panmail"
)

// panmailChannelConfig reads the push and WhatsApp keys of a panmail sink, as
// the sink form writes them. Only the configured channel's are used; the
// others are read anyway, because they cost nothing and a channel switched in
// the form leaves its old keys behind.
//
// The choices — platform, priority, ttl, mode, header format — are passed as
// typed, because each may be a template; the sink checks a fixed one when it
// is built and a templated one per message.
func panmailChannelConfig(c hermod.StringMap, split func(string) []string) (sinkpanmail.PushConfig, sinkpanmail.WhatsAppConfig) {
	push := sinkpanmail.PushConfig{
		Tokens:           split("push_tokens"),
		Topic:            c["push_topic"],
		Condition:        c["push_condition"],
		Platform:         c["push_platform"],
		Title:            c["push_title"],
		Body:             c["push_body"],
		ImageURL:         c["push_image_url"],
		Sound:            c["push_sound"],
		AndroidChannelID: c["push_android_channel_id"],
		AndroidPriority:  c["push_android_priority"],
		DataJSON:         c["push_data_json"],
		CollapseKey:      c["push_collapse_key"],
		RecipientID:      c["push_recipient_id"],
		TTL:              c["push_ttl"],
	}

	header := map[string]string{}
	for key, param := range map[string]string{"whatsapp_header_url": "url", "whatsapp_header_filename": "filename"} {
		if v := strings.TrimSpace(c[key]); v != "" {
			header[param] = v
		}
	}
	whatsApp := sinkpanmail.WhatsAppConfig{
		TemplateID:   c["whatsapp_template_id"],
		Language:     c["whatsapp_language"],
		To:           split("whatsapp_to"),
		Name:         c["whatsapp_name"],
		Values:       templateValues(c["whatsapp_values"]),
		Mode:         c["whatsapp_mode"],
		SendName:     c["whatsapp_send_name"],
		HeaderFormat: c["whatsapp_header_format"],
		HeaderParams: header,
		ButtonsJSON:  c["whatsapp_buttons_json"],
	}
	return push, whatsApp
}

// panmailTelegramConfig reads the Telegram keys of a panmail sink, as the
// sink form writes them. The bot is the sink's provider id.
func panmailTelegramConfig(c hermod.StringMap, split func(string) []string) sinkpanmail.TelegramConfig {
	return sinkpanmail.TelegramConfig{
		ChatIDs:            split("telegram_chat_ids"),
		ChatName:           c["telegram_chat_name"],
		Type:               c["telegram_type"],
		Text:               c["telegram_text"],
		ParseMode:          c["telegram_parse_mode"],
		MediaURL:           c["telegram_media_url"],
		MediaID:            c["telegram_media_id"],
		ButtonsJSON:        c["telegram_buttons_json"],
		Silent:             c["telegram_silent"] == "true",
		ProtectContent:     c["telegram_protect_content"] == "true",
		DisableLinkPreview: c["telegram_disable_link_preview"] == "true",
		SendName:           c["telegram_send_name"],
	}
}

// templateValues reads one value per line, dropping blank lines at the end. A value
// can hold a comma, which is why template values are not comma-separated.
func templateValues(raw string) []string {
	raw = strings.TrimRight(strings.ReplaceAll(raw, "\r\n", "\n"), "\n ")
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	return strings.Split(raw, "\n")
}

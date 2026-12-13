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
	"fmt"
	"strings"
	"time"

	"github.com/gsoultan/hermod"
	sinkpanmail "github.com/gsoultan/hermod/pkg/comm/sink/panmail"
)

// panmailChannelConfig reads the push and WhatsApp keys of a panmail sink, as
// the sink form writes them. Only the configured channel's are used; the
// others are read anyway, because they cost nothing and a channel switched in
// the form leaves its old keys behind.
//
// A value the parser cannot read is refused rather than read as zero: a push
// ttl of zero means "the provider's default", which is not what was typed.
func panmailChannelConfig(c hermod.StringMap, split func(string) []string) (sinkpanmail.PushConfig, sinkpanmail.WhatsAppConfig, error) {
	var ttl time.Duration
	if raw := strings.TrimSpace(c["push_ttl"]); raw != "" {
		parsed, err := time.ParseDuration(raw)
		if err != nil {
			return sinkpanmail.PushConfig{}, sinkpanmail.WhatsAppConfig{},
				fmt.Errorf("panmail sink: push_ttl %q is not a duration such as 1h or 30m: %w", raw, err)
		}
		ttl = parsed
	}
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
		TTL:              ttl,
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
	return push, whatsApp, nil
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

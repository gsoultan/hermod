// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package discord

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/gsoultan/hermod/pkg/infra/httpclient"

	"github.com/gsoultan/hermod"
)

// DiscordSink implements the hermod.Sink interface for Discord.
type DiscordSink struct {
	webhookURL string
	token      string
	channelID  string
	formatter  hermod.Formatter
	baseURL    string // Added for testing
}

// NewDiscordSink creates a new DiscordSink.
func NewDiscordSink(webhookURL, token, channelID string, formatter hermod.Formatter) *DiscordSink {
	return &DiscordSink{
		webhookURL: webhookURL,
		token:      token,
		channelID:  channelID,
		formatter:  formatter,
		baseURL:    "https://discord.com/api/v10",
	}
}

// Write sends a message to Discord.
func (s *DiscordSink) Write(ctx context.Context, msg hermod.Message) error {
	return s.write(ctx, msg, nil)
}

// write sends msg. With out set it asks Discord for the message it created:
// the bot API with a nonce Discord enforces, so a repeat of the same record
// returns the first message instead of posting a second; a webhook with
// wait=true.
func (s *DiscordSink) write(ctx context.Context, msg hermod.Message, out *sentMessage) error {
	if msg == nil {
		return nil
	}

	var data []byte
	var err error
	if s.formatter != nil {
		data, err = s.formatter.Format(msg)
	} else {
		data = msg.Payload()
	}

	if err != nil {
		return fmt.Errorf("failed to format message: %w", err)
	}

	content := string(data)
	if content == "" {
		return nil
	}

	// Discord content limit is 2000 characters
	if len(content) > 2000 {
		content = content[:1997] + "..."
	}

	if s.webhookURL != "" {
		return s.sendWebhook(ctx, content, out)
	}

	if s.token != "" && s.channelID != "" {
		return s.sendBotMessage(ctx, content, nonceFor(msg, out), out)
	}

	return errors.New("discord sink not configured: missing webhook_url or token/channel_id")
}

func (s *DiscordSink) sendWebhook(ctx context.Context, content string, out *sentMessage) error {
	body, _ := json.Marshal(map[string]string{
		"content": content,
	})

	target := s.webhookURL
	if out != nil {
		target = withWait(target)
	}
	// The webhook URL is the credential, so neither error may quote it.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewBuffer(body))
	if err != nil {
		return httpclient.RedactURLError(err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := httpclient.DataClient.Do(req)
	if err != nil {
		return httpclient.RedactURLError(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		return fmt.Errorf("discord webhook returned status: %d", resp.StatusCode)
	}

	return readSent(resp, out)
}

func (s *DiscordSink) sendBotMessage(ctx context.Context, content, nonce string, out *sentMessage) error {
	apiURL := fmt.Sprintf("%s/channels/%s/messages", s.baseURL, s.channelID)
	fields := map[string]any{"content": content}
	if nonce != "" {
		fields["nonce"] = nonce
		fields["enforce_nonce"] = true
	}
	body, _ := json.Marshal(fields)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL, bytes.NewBuffer(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bot "+s.token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := httpclient.DataClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		return fmt.Errorf("discord bot api returned status: %d", resp.StatusCode)
	}

	return readSent(resp, out)
}

// WriteBatch sends multiple messages to Discord.
func (s *DiscordSink) WriteBatch(ctx context.Context, msgs []hermod.Message) error {
	for _, msg := range msgs {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
			if err := s.Write(ctx, msg); err != nil {
				return err
			}
		}
	}
	return nil
}

// Ping checks the connection to Discord.
func (s *DiscordSink) Ping(ctx context.Context) error {
	if s.webhookURL != "" {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.webhookURL, nil)
		if err != nil {
			return httpclient.RedactURLError(err)
		}
		resp, err := httpclient.DataClient.Do(req)
		if err != nil {
			return httpclient.RedactURLError(err)
		}
		defer resp.Body.Close()
		// Webhook GET usually returns 200 with some metadata
		if resp.StatusCode >= 400 && resp.StatusCode != http.StatusMethodNotAllowed {
			return fmt.Errorf("discord webhook ping failed with status: %d", resp.StatusCode)
		}
		return nil
	}

	if s.token != "" {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.baseURL+"/users/@me", nil)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bot "+s.token)
		resp, err := httpclient.DataClient.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("discord bot token invalid: %d", resp.StatusCode)
		}
		return nil
	}

	return errors.New("discord sink not configured")
}

// Close closes the Discord sink.
func (s *DiscordSink) Close() error {
	return nil
}

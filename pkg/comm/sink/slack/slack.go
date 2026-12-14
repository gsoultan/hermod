// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package slack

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

// SlackSink implements the hermod.Sink interface for Slack.
type SlackSink struct {
	webhookURL string
	token      string
	channelID  string
	formatter  hermod.Formatter
	baseURL    string // Added for testing

	// inDoubt holds the keys of continuing sends that went out and got no
	// answer. Before such a record is sent again, the channel is searched
	// for it (see WriteAnswer).
	inDoubt doubts
}

// NewSlackSink creates a new SlackSink.
func NewSlackSink(webhookURL, token, channelID string, formatter hermod.Formatter) *SlackSink {
	return &SlackSink{
		webhookURL: webhookURL,
		token:      token,
		channelID:  channelID,
		formatter:  formatter,
		baseURL:    "https://slack.com/api",
	}
}

// Write sends a message to Slack.
func (s *SlackSink) Write(ctx context.Context, msg hermod.Message) error {
	if msg == nil {
		return nil
	}
	text, err := s.text(msg)
	if err != nil || text == "" {
		return err
	}

	if s.webhookURL != "" {
		return s.sendWebhook(ctx, text)
	}

	if s.token != "" && s.channelID != "" {
		return s.sendBotMessage(ctx, text)
	}

	return errors.New("slack sink not configured: missing webhook_url or token/channel_id")
}

// text is msg as the message to post.
func (s *SlackSink) text(msg hermod.Message) (string, error) {

	var data []byte
	var err error
	if s.formatter != nil {
		data, err = s.formatter.Format(msg)
	} else {
		data = msg.Payload()
	}

	if err != nil {
		return "", fmt.Errorf("failed to format message: %w", err)
	}
	return string(data), nil
}

func (s *SlackSink) sendWebhook(ctx context.Context, text string) error {
	body, _ := json.Marshal(map[string]string{
		"text": text,
	})

	// The webhook URL is the credential, so neither error may quote it.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.webhookURL, bytes.NewBuffer(body))
	if err != nil {
		return httpclient.RedactURLError(err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := httpclient.DataClient.Do(req)
	if err != nil {
		return httpclient.RedactURLError(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("slack webhook returned status: %d", resp.StatusCode)
	}

	return nil
}

func (s *SlackSink) sendBotMessage(ctx context.Context, text string) error {
	return s.postMessage(ctx, s.channelID, "", text, "", nil)
}

// PostReply posts text to a channel other than the sink's, in the thread
// threadTS when it is not empty. A chat source answers the conversation it was
// asked in with it, through the bot token the sink is built with.
func (s *SlackSink) PostReply(ctx context.Context, channel, threadTS, text string) error {
	if s.token == "" {
		return errors.New("slack reply needs a bot token")
	}
	return s.postMessage(ctx, channel, threadTS, text, "", nil)
}

// SetBaseURL overrides the Web API root this sink talks to. An empty string
// leaves the default in place.
func (s *SlackSink) SetBaseURL(u string) {
	if u != "" {
		s.baseURL = u
	}
}

// postMessage posts text. A key marks the message with Slack metadata, so a
// send can be found again (findSent); out receives what Slack created.
func (s *SlackSink) postMessage(ctx context.Context, channel, threadTS, text, key string, out *postedMessage) error {
	apiURL := s.baseURL + "/chat.postMessage"
	fields := map[string]any{
		"channel": channel,
		"text":    text,
	}
	if threadTS != "" {
		fields["thread_ts"] = threadTS
	}
	if key != "" {
		fields["metadata"] = sendMetadata(key)
	}
	body, _ := json.Marshal(fields)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL, bytes.NewBuffer(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+s.token)
	req.Header.Set("Content-Type", "application/json; charset=utf-8")

	resp, err := httpclient.DataClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	var result struct {
		OK      bool   `json:"ok"`
		Error   string `json:"error"`
		Channel string `json:"channel"`
		TS      string `json:"ts"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return err
	}

	if !result.OK {
		return fmt.Errorf("slack api error: %s", result.Error)
	}
	if out != nil {
		out.Channel, out.TS = result.Channel, result.TS
	}
	return nil
}

// WriteBatch sends multiple messages to Slack.
func (s *SlackSink) WriteBatch(ctx context.Context, msgs []hermod.Message) error {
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

// Ping checks the connection to Slack.
func (s *SlackSink) Ping(ctx context.Context) error {
	if s.webhookURL != "" {
		req, err := http.NewRequestWithContext(ctx, http.MethodHead, s.webhookURL, nil)
		if err != nil {
			return httpclient.RedactURLError(err)
		}
		resp, err := httpclient.DataClient.Do(req)
		if err != nil {
			return httpclient.RedactURLError(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 400 && resp.StatusCode != http.StatusMethodNotAllowed {
			return fmt.Errorf("slack webhook ping failed: %d", resp.StatusCode)
		}
		return nil
	}

	if s.token != "" {
		apiURL := s.baseURL + "/auth.test"
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+s.token)
		resp, err := httpclient.DataClient.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()

		var result struct {
			OK bool `json:"ok"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&result)
		if !result.OK {
			return errors.New("slack token invalid")
		}
		return nil
	}

	return errors.New("slack sink not configured")
}

// Close closes the Slack sink.
func (s *SlackSink) Close() error {
	return nil
}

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
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/message"
	"github.com/gsoultan/hermod/pkg/infra/ackwatermark"
)

// SlackSource implements the hermod.Source interface for polling Slack messages.
type SlackSource struct {
	token         string
	channelID     string
	interval      time.Duration
	lastTimestamp string
	// acked is the cursor that may be persisted. lastTimestamp above runs
	// ahead to fetch the next page, and persisting that is what lost the rest
	// of a page on every restart mid-page.
	acked        ackwatermark.Tracker
	client       *http.Client
	items        []map[string]any
	currentIndex int
	lastPoll     time.Time
	baseURL      string
	mu           sync.Mutex
}

// NewSlackSource creates a new SlackSource.
func NewSlackSource(token, channelID string, interval time.Duration) *SlackSource {
	if interval == 0 {
		interval = 10 * time.Second
	}
	return &SlackSource{
		token:     token,
		channelID: channelID,
		interval:  interval,
		client: &http.Client{
			Timeout: 30 * time.Second,
		},
		baseURL: "https://slack.com/api",
	}
}

// Read returns the next item, polling until there is one.
//
// It loops rather than calling itself after an empty poll: the recursion
// deepened the stack by a frame per empty poll, and kept each poll's deferred
// response close pending, until something finally arrived; a quiet feed
// polled every second held tens of thousands of frames a day.
func (s *SlackSource) Read(ctx context.Context) (hermod.Message, error) {
	for {
		msg, err := s.poll(ctx)
		if !errors.Is(err, errNothingNew) {
			return msg, err
		}
	}
}

// errNothingNew is poll's answer when a poll found nothing new.
var errNothingNew = errors.New("nothing new")

// poll returns the next held item, or polls once for more.
//
//nolint:gocognit,gocyclo,funlen // pre-existing; this change only moved Read's body here unchanged, replacing its recursion with errNothingNew
func (s *SlackSource) poll(ctx context.Context) (hermod.Message, error) {
	s.mu.Lock()
	if s.currentIndex < len(s.items) {
		item := s.items[s.currentIndex]
		s.currentIndex++
		s.mu.Unlock()
		return s.messageFromData(item), nil
	}

	// Wait for interval
	if !s.lastPoll.IsZero() {
		nextRun := s.lastPoll.Add(s.interval)
		s.mu.Unlock()
		if time.Now().Before(nextRun) {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Until(nextRun)):
			}
		}
		s.mu.Lock()
	}

	s.lastPoll = time.Now()
	s.items = nil
	s.currentIndex = 0
	lastTimestamp := s.lastTimestamp
	s.mu.Unlock()

	apiURL := fmt.Sprintf("%s/conversations.history?channel=%s&limit=50", s.baseURL, s.channelID)
	if lastTimestamp != "" {
		apiURL = fmt.Sprintf("%s&oldest=%s", apiURL, lastTimestamp)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+s.token)

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var result struct {
		OK       bool             `json:"ok"`
		Messages []map[string]any `json:"messages"`
		Error    string           `json:"error"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}

	if !result.OK {
		return nil, fmt.Errorf("slack api error: %s", result.Error)
	}

	if len(result.Messages) == 0 {
		// No new messages, wait and try again
		return nil, errNothingNew
	}

	// Slack returns messages newest first. We want oldest first for sequential processing.
	for i, j := 0, len(result.Messages)-1; i < j; i, j = i+1, j-1 {
		result.Messages[i], result.Messages[j] = result.Messages[j], result.Messages[i]
	}

	s.mu.Lock()
	s.items = result.Messages
	// Keep the cursor when the API leaves the field out, rather than
	// panicking, or starting the feed over and redelivering it.
	if cursor, ok := s.items[len(s.items)-1]["ts"].(string); ok && cursor != "" {
		s.lastTimestamp = cursor
	}

	item := s.items[0]
	s.currentIndex = 1
	s.mu.Unlock()

	return s.messageFromData(item), nil
}

func (s *SlackSource) messageFromData(data map[string]any) hermod.Message {
	ts, _ := data["ts"].(string)
	msg := message.AcquireMessage()
	msg.SetID(ts)
	// A Slack message's ts is both its identity and its position in the
	// channel, so it is the cursor this item represents.
	s.acked.Emitted(ts, ts)
	msg.SetOperation(hermod.OpCreate)
	msg.SetMetadata("source", "slack")
	msg.SetMetadata("channel_id", s.channelID)

	if user, ok := data["user"].(string); ok {
		msg.SetMetadata("user_id", user)
	}

	for k, v := range data {
		msg.SetData(k, v)
	}

	if text, ok := data["text"].(string); ok {
		msg.SetPayload([]byte(text))
	}

	return msg
}

// Ack acknowledges a message.
func (s *SlackSource) Ack(ctx context.Context, msg hermod.Message) error {
	if msg != nil {
		s.acked.Ack(msg.ID())
	}
	return nil
}

// Ping checks the connection to Slack.
func (s *SlackSource) Ping(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.baseURL+"/auth.test", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+s.token)
	resp, err := s.client.Do(req)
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

// GetState returns the current state of the source.
func (s *SlackSource) GetState() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	// The acknowledged mark, not lastTimestamp. lastTimestamp is where the
	// next fetch starts and is deliberately ahead of what has been delivered;
	// storing it is what made a crash mid-page lose the rest.
	return map[string]string{
		"last_timestamp": s.acked.Mark(),
	}
}

// SetState sets the current state of the source.
func (s *SlackSource) SetState(state map[string]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ts, ok := state["last_timestamp"]; ok {
		// Both: the fetch resumes from the acknowledged point, and the mark
		// starts there so it never goes backwards.
		s.lastTimestamp = ts
		s.acked.SetMark(ts)
	}
}

// Close closes the Slack source.
func (s *SlackSource) Close() error {
	return nil
}

// SetBaseURL overrides the vendor endpoint this connector talks to.
//
// The hostname is hardcoded in the constructor, which made the connector
// impossible to exercise without dialling the live API -- so it sat outside the
// conformance suite, untested, while connectors that took an address were
// covered. This is the seam that closes that gap: point it at a test server or
// a dead address and the contract can be checked offline.
//
// An empty string leaves the default in place, so a caller that has nothing to
// override does not have to special-case it.
func (s *SlackSource) SetBaseURL(u string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if u != "" {
		s.baseURL = u
	}
}

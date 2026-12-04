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
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/message"
	"github.com/gsoultan/hermod/pkg/infra/ackwatermark"
)

// DiscordSource implements the hermod.Source interface for polling Discord messages.
type DiscordSource struct {
	token         string
	channelID     string
	interval      time.Duration
	lastMessageID string
	// acked is the cursor that may be persisted. lastMessageID above runs
	// ahead to fetch the next page, and persisting that is what lost the
	// rest of a page on every restart mid-page.
	acked        ackwatermark.Tracker
	client       *http.Client
	items        []map[string]any
	currentIndex int
	lastPoll     time.Time
	baseURL      string
	mu           sync.Mutex
}

// NewDiscordSource creates a new DiscordSource.
func NewDiscordSource(token, channelID string, interval time.Duration) *DiscordSource {
	if interval == 0 {
		interval = 10 * time.Second
	}
	return &DiscordSource{
		token:     token,
		channelID: channelID,
		interval:  interval,
		client: &http.Client{
			Timeout: 30 * time.Second,
		},
		baseURL: "https://discord.com/api/v10",
	}
}

// Read returns the next item, polling until there is one.
//
// It loops rather than calling itself after an empty poll: the recursion
// deepened the stack by a frame per empty poll, and kept each poll's deferred
// response close pending, until something finally arrived; a quiet feed
// polled every second held tens of thousands of frames a day.
func (s *DiscordSource) Read(ctx context.Context) (hermod.Message, error) {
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
func (s *DiscordSource) poll(ctx context.Context) (hermod.Message, error) {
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
	lastMessageID := s.lastMessageID
	s.mu.Unlock()

	apiURL := fmt.Sprintf("%s/channels/%s/messages?limit=50", s.baseURL, s.channelID)
	if lastMessageID != "" {
		apiURL = fmt.Sprintf("%s&after=%s", apiURL, lastMessageID)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bot "+s.token)

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("discord api returned status %d: %s", resp.StatusCode, string(body))
	}

	var newMessages []map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&newMessages); err != nil {
		return nil, err
	}

	if len(newMessages) == 0 {
		// No new messages, wait and try again
		return nil, errNothingNew
	}

	s.mu.Lock()
	// Discord returns messages in reverse chronological order normally,
	// but when using 'after', it returns them in chronological order (oldest first).
	s.items = newMessages
	// Keep the cursor when the API leaves the field out, rather than
	// panicking, or starting the feed over and redelivering it.
	if cursor, ok := s.items[len(s.items)-1]["id"].(string); ok && cursor != "" {
		s.lastMessageID = cursor
	}

	item := s.items[0]
	s.currentIndex = 1
	s.mu.Unlock()

	return s.messageFromData(item), nil
}

func (s *DiscordSource) messageFromData(data map[string]any) hermod.Message {
	msg := message.AcquireMessage()
	id, _ := data["id"].(string)
	msg.SetID(id)
	// A Discord message id is both its identity and its position in the
	// channel, so it is the cursor this item represents. Recorded here so the
	// mark can only pass it once it has been acknowledged.
	s.acked.Emitted(id, id)
	msg.SetOperation(hermod.OpCreate)
	msg.SetMetadata("source", "discord")
	msg.SetMetadata("channel_id", s.channelID)

	if author, ok := data["author"].(map[string]any); ok {
		// Read leniently: a field Discord leaves out (a webhook or a
		// deleted user's message) used to panic the source.
		authorID, _ := author["id"].(string)
		username, _ := author["username"].(string)
		msg.SetMetadata("author_id", authorID)
		msg.SetMetadata("author_username", username)
	}

	for k, v := range data {
		msg.SetData(k, v)
	}

	if content, ok := data["content"].(string); ok {
		msg.SetPayload([]byte(content))
	}

	return msg
}

// Ack acknowledges a message.
func (s *DiscordSource) Ack(ctx context.Context, msg hermod.Message) error {
	if msg != nil {
		s.acked.Ack(msg.ID())
	}
	return nil
}

// Ping checks the connection to Discord.
func (s *DiscordSource) Ping(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.baseURL+"/users/@me", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bot "+s.token)
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("discord bot token invalid: %d", resp.StatusCode)
	}
	return nil
}

// GetState returns the current state of the source.
func (s *DiscordSource) GetState() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return map[string]string{
		"last_message_id": s.acked.Mark(),
	}
}

// SetState sets the current state of the source.
func (s *DiscordSource) SetState(state map[string]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id, ok := state["last_message_id"]; ok {
		s.lastMessageID = id
		// The mark starts where the fetch resumes, so it never goes back.
		s.acked.SetMark(id)
	}
}

// Close closes the Discord source.
func (s *DiscordSource) Close() error {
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
func (s *DiscordSource) SetBaseURL(u string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if u != "" {
		s.baseURL = u
	}
}

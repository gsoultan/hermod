// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package tiktok

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/message"
	"github.com/gsoultan/hermod/pkg/infra/ackwatermark"
)

// TikTokSource implements the hermod.Source interface for polling TikTok videos.
type TikTokSource struct {
	accessToken string
	interval    time.Duration
	cursor      int64
	// acked is the cursor that may be persisted. cursor above is the
	// page token the API returned for the *whole* page, so it only
	// becomes safe once every item in that page is acknowledged.
	acked        ackwatermark.Tracker
	client       *http.Client
	items        []map[string]any
	currentIndex int
	lastPoll     time.Time
	baseURL      string
	mode         string // "videos", "comments", "statistics"
	mu           sync.Mutex
}

// NewTikTokSource creates a new TikTokSource.
func NewTikTokSource(accessToken string, interval time.Duration, mode string) *TikTokSource {
	if interval == 0 {
		interval = 60 * time.Second
	}
	if mode == "" {
		mode = "videos"
	}
	return &TikTokSource{
		accessToken: accessToken,
		interval:    interval,
		mode:        mode,
		client: &http.Client{
			Timeout: 30 * time.Second,
		},
		baseURL: "https://open.tiktokapis.com/v2",
	}
}

// Read returns the next item, polling until there is one.
//
// It loops rather than calling itself after an empty poll: the recursion
// deepened the stack by a frame per empty poll, and kept each poll's deferred
// response close pending, until something finally arrived; a quiet feed
// polled every second held tens of thousands of frames a day.
func (s *TikTokSource) Read(ctx context.Context) (hermod.Message, error) {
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
func (s *TikTokSource) poll(ctx context.Context) (hermod.Message, error) {
	s.mu.Lock()
	if s.currentIndex < len(s.items) {
		item := s.items[s.currentIndex]
		s.currentIndex++
		last := s.currentIndex == len(s.items)
		token := strconv.FormatInt(s.cursor, 10)
		s.mu.Unlock()
		return s.emit(item, last, token), nil
	}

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
	s.mu.Unlock()

	// The token travels in the Authorization header below, which is how
	// TikTok's v2 API authenticates. It was also appended to these URLs as
	// ?access_token=, which added nothing but places for it to be recorded:
	// every failed request's error text and every proxy's access log.
	var apiURL string
	switch s.mode {
	case "comments":
		// Mock/Generic endpoint for comments
		apiURL = s.baseURL + "/video/comments/list/"
	case "statistics":
		// Mock/Generic endpoint for user statistics
		apiURL = s.baseURL + "/user/stats/"
	default:
		// Default: video list
		apiURL = s.baseURL + "/video/list/"
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+s.accessToken)

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		var errRes map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&errRes)
		return nil, fmt.Errorf("tiktok api returned status %d: %v", resp.StatusCode, errRes["error"])
	}

	var result struct {
		Data struct {
			Videos []map[string]any `json:"videos"`
			Cursor int64            `json:"cursor"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}

	if len(result.Data.Videos) == 0 {
		return nil, errNothingNew
	}

	s.mu.Lock()
	s.items = result.Data.Videos
	s.cursor = result.Data.Cursor

	item := s.items[0]
	s.currentIndex = 1
	last := len(s.items) == 1
	token := strconv.FormatInt(s.cursor, 10)
	s.mu.Unlock()

	return s.emit(item, last, token), nil
}

// emit builds the message and records what it means for the stored cursor.
//
// Only the page's final item carries the page token. TikTok's cursor addresses
// a page, not an item, so storing it after the first acknowledgement of a page
// would say the whole page was consumed and lose the rest of it.
func (s *TikTokSource) emit(data map[string]any, last bool, token string) hermod.Message {
	msg := s.messageFromData(data)
	cursor := ""
	if last {
		cursor = token
	}
	s.acked.Emitted(msg.ID(), cursor)
	return msg
}

func (s *TikTokSource) messageFromData(data map[string]any) hermod.Message {
	msg := message.AcquireMessage()
	if id, ok := data["id"].(string); ok {
		msg.SetID(id)
	}
	msg.SetOperation(hermod.OpCreate)
	msg.SetMetadata("source", "tiktok")
	msg.SetMetadata("mode", s.mode)

	for k, v := range data {
		msg.SetData(k, v)
	}

	if title, ok := data["title"].(string); ok {
		msg.SetPayload([]byte(title))
	}

	return msg
}

// Ack acknowledges a message.
func (s *TikTokSource) Ack(ctx context.Context, msg hermod.Message) error {
	if msg != nil {
		s.acked.Ack(msg.ID())
	}
	return nil
}

// Ping checks the connection to TikTok.
func (s *TikTokSource) Ping(ctx context.Context) error {
	apiURL := s.baseURL + "/user/info/"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+s.accessToken)
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("tiktok token invalid: %d", resp.StatusCode)
	}
	return nil
}

// GetState returns the current state of the source.
func (s *TikTokSource) GetState() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return map[string]string{
		"cursor": s.acked.Mark(),
	}
}

// SetState sets the current state of the source.
func (s *TikTokSource) SetState(state map[string]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cursor, ok := state["cursor"]; ok {
		fmt.Sscanf(cursor, "%d", &s.cursor)
		// The mark starts where the fetch resumes, so it never goes back.
		s.acked.SetMark(cursor)
	}
}

// Close closes the TikTok source.
func (s *TikTokSource) Close() error {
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
func (s *TikTokSource) SetBaseURL(u string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if u != "" {
		s.baseURL = u
	}
}

// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package twitter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/message"
	"github.com/gsoultan/hermod/pkg/infra/ackwatermark"
)

// TwitterSource implements the hermod.Source interface for polling Twitter (X) tweets.
type TwitterSource struct {
	token    string
	query    string
	interval time.Duration
	sinceID  string
	// acked is the cursor that may be persisted. sinceID above runs
	// ahead to fetch the next page, and persisting that is what lost the
	// rest of a page on every restart mid-page.
	acked        ackwatermark.Tracker
	client       *http.Client
	items        []map[string]any
	currentIndex int
	lastPoll     time.Time
	baseURL      string
	mode         string // "search", "mentions", "metrics"
	mu           sync.Mutex
}

// NewTwitterSource creates a new TwitterSource.
func NewTwitterSource(token, query string, interval time.Duration, mode string) *TwitterSource {
	if interval == 0 {
		interval = 60 * time.Second
	}
	if mode == "" {
		mode = "search"
	}
	return &TwitterSource{
		token:    token,
		query:    query,
		interval: interval,
		mode:     mode,
		client: &http.Client{
			Timeout: 30 * time.Second,
		},
		baseURL: "https://api.twitter.com/2",
	}
}

// Read returns the next item, polling until there is one.
//
// It loops rather than calling itself after an empty poll: the recursion
// deepened the stack by a frame per empty poll, and kept each poll's deferred
// response close pending, until something finally arrived; a quiet feed
// polled every second held tens of thousands of frames a day.
func (s *TwitterSource) Read(ctx context.Context) (hermod.Message, error) {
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
func (s *TwitterSource) poll(ctx context.Context) (hermod.Message, error) {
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
	sinceID := s.sinceID
	s.mu.Unlock()

	var apiURL string
	switch s.mode {
	case "mentions":
		// Get user ID first then mentions
		userReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, s.baseURL+"/users/me", nil)
		userReq.Header.Set("Authorization", "Bearer "+s.token)
		userResp, err := s.client.Do(userReq)
		if err != nil {
			return nil, err
		}
		defer userResp.Body.Close()
		var userResult struct {
			Data struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		if json.NewDecoder(userResp.Body).Decode(&userResult) != nil {
			return nil, errors.New("failed to get twitter user info")
		}
		apiURL = fmt.Sprintf("%s/users/%s/mentions?max_results=10", s.baseURL, userResult.Data.ID)

	case "metrics":
		// Get recent tweets and then their metrics
		apiURL = fmt.Sprintf("%s/tweets/search/recent?query=%s&max_results=10&tweet.fields=public_metrics", s.baseURL, url.QueryEscape(s.query))

	default:
		apiURL = fmt.Sprintf("%s/tweets/search/recent?query=%s&max_results=10", s.baseURL, url.QueryEscape(s.query))
	}

	if sinceID != "" && s.mode != "metrics" {
		apiURL = fmt.Sprintf("%s&since_id=%s", apiURL, sinceID)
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

	if resp.StatusCode != http.StatusOK {
		var errRes map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&errRes)
		return nil, fmt.Errorf("twitter api returned status %d: %v", resp.StatusCode, errRes["detail"])
	}

	var result struct {
		Data []map[string]any `json:"data"`
		Meta struct {
			NewestID string `json:"newest_id"`
		} `json:"meta"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}

	if len(result.Data) == 0 {
		return nil, errNothingNew
	}

	s.mu.Lock()
	s.items = result.Data
	if result.Meta.NewestID != "" {
		s.sinceID = result.Meta.NewestID
	}

	item := s.items[0]
	s.currentIndex = 1
	s.mu.Unlock()

	return s.messageFromData(item), nil
}

func (s *TwitterSource) messageFromData(data map[string]any) hermod.Message {
	msg := message.AcquireMessage()
	id, _ := data["id"].(string)
	msg.SetID(id)
	// A tweet id is both its identity and its position in the timeline, so it
	// is the cursor this item represents. Recorded here so the mark can only
	// pass it once it has been acknowledged.
	s.acked.Emitted(id, id)
	msg.SetOperation(hermod.OpCreate)
	msg.SetMetadata("source", "twitter")
	msg.SetMetadata("query", s.query)
	msg.SetMetadata("mode", s.mode)

	for k, v := range data {
		msg.SetData(k, v)
	}

	if text, ok := data["text"].(string); ok {
		msg.SetPayload([]byte(text))
	}

	return msg
}

// Ack acknowledges a message.
func (s *TwitterSource) Ack(ctx context.Context, msg hermod.Message) error {
	if msg != nil {
		s.acked.Ack(msg.ID())
	}
	return nil
}

// Ping checks the connection to Twitter.
func (s *TwitterSource) Ping(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.baseURL+"/users/me", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+s.token)
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("twitter token invalid: %d", resp.StatusCode)
	}
	return nil
}

// GetState returns the current state of the source.
func (s *TwitterSource) GetState() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return map[string]string{
		"since_id": s.acked.Mark(),
	}
}

// SetState sets the current state of the source.
func (s *TwitterSource) SetState(state map[string]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id, ok := state["since_id"]; ok {
		s.sinceID = id
		// The mark starts where the fetch resumes, so it never goes back.
		s.acked.SetMark(id)
	}
}

// Close closes the Twitter source.
func (s *TwitterSource) Close() error {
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
func (s *TwitterSource) SetBaseURL(u string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if u != "" {
		s.baseURL = u
	}
}

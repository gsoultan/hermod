// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package linkedin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/message"
	"github.com/gsoultan/hermod/pkg/infra/ackwatermark"
)

// LinkedInSource implements the hermod.Source interface for polling LinkedIn UGC posts.
type LinkedInSource struct {
	accessToken string
	personURN   string
	interval    time.Duration
	sinceID     string
	// acked is the cursor that may be persisted. sinceID above runs
	// ahead to fetch the next page, and persisting that is what lost the
	// rest of a page on every restart mid-page.
	acked        ackwatermark.Tracker
	client       *http.Client
	items        []map[string]any
	currentIndex int
	lastPoll     time.Time
	baseURL      string
}

// NewLinkedInSource creates a new LinkedInSource.
func NewLinkedInSource(accessToken, personURN string, interval time.Duration) *LinkedInSource {
	if interval == 0 {
		interval = 60 * time.Second
	}
	return &LinkedInSource{
		accessToken: accessToken,
		personURN:   personURN,
		interval:    interval,
		client: &http.Client{
			Timeout: 30 * time.Second,
		},
		baseURL: "https://api.linkedin.com/v2",
	}
}

// Read returns the next item, polling until there is one.
//
// It loops rather than calling itself after an empty poll: the recursion
// deepened the stack by a frame per empty poll, and kept each poll's deferred
// response close pending, until something finally arrived; a quiet feed
// polled every second held tens of thousands of frames a day.
func (s *LinkedInSource) Read(ctx context.Context) (hermod.Message, error) {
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
func (s *LinkedInSource) poll(ctx context.Context) (hermod.Message, error) {
	if s.currentIndex < len(s.items) {
		item := s.items[s.currentIndex]
		s.currentIndex++
		return s.messageFromData(item), nil
	}

	if !s.lastPoll.IsZero() {
		nextRun := s.lastPoll.Add(s.interval)
		if time.Now().Before(nextRun) {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Until(nextRun)):
			}
		}
	}

	s.lastPoll = time.Now()
	s.items = nil
	s.currentIndex = 0

	apiURL := fmt.Sprintf("%s/ugcPosts?q=author&author=%s&count=20", s.baseURL, s.personURN)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+s.accessToken)
	req.Header.Set("X-Restli-Protocol-Version", "2.0.0")

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		var errRes map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&errRes)
		return nil, fmt.Errorf("linkedin api returned status %d: %v", resp.StatusCode, errRes["message"])
	}

	var result struct {
		Elements []map[string]any `json:"elements"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}

	var filtered []map[string]any
	foundSince := false
	for _, item := range result.Elements {
		if s.sinceID != "" && item["id"] == s.sinceID {
			foundSince = true
			break
		}
		filtered = append(filtered, item)
	}

	if len(filtered) == 0 && (s.sinceID == "" || foundSince) {
		return nil, errNothingNew
	}

	// LinkedIn returns newest first usually.
	s.items = filtered
	if len(result.Elements) > 0 {
		// Keep the cursor when the API leaves the field out, rather than
		// panicking, or starting the feed over and redelivering it.
		if cursor, ok := result.Elements[0]["id"].(string); ok && cursor != "" {
			s.sinceID = cursor
		}
	}

	item := s.items[0]
	s.currentIndex = 1
	return s.messageFromData(item), nil
}

func (s *LinkedInSource) messageFromData(data map[string]any) hermod.Message {
	msg := message.AcquireMessage()
	if id, ok := data["id"].(string); ok {
		msg.SetID(id)
		// The item's own position in the feed: the cursor this message
		// represents, recorded so the mark can only pass it once it is acked.
		s.acked.Emitted(id, id)
	}
	msg.SetOperation(hermod.OpCreate)
	msg.SetMetadata("source", "linkedin")
	msg.SetMetadata("author", s.personURN)

	for k, v := range data {
		msg.SetData(k, v)
	}

	// Try to extract text from UGC post structure
	if specificContent, ok := data["specificContent"].(map[string]any); ok {
		if shareContent, ok := specificContent["com.linkedin.ugc.ShareContent"].(map[string]any); ok {
			if shareCommentary, ok := shareContent["shareCommentary"].(map[string]any); ok {
				if text, ok := shareCommentary["text"].(string); ok {
					msg.SetPayload([]byte(text))
				}
			}
		}
	}

	return msg
}

// Ack acknowledges a message.
func (s *LinkedInSource) Ack(ctx context.Context, msg hermod.Message) error {
	if msg != nil {
		s.acked.Ack(msg.ID())
	}
	return nil
}

// Ping checks the connection to LinkedIn.
func (s *LinkedInSource) Ping(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.baseURL+"/me", nil)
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
		return fmt.Errorf("linkedin token invalid: %d", resp.StatusCode)
	}
	return nil
}

// GetState returns the current state of the source.
func (s *LinkedInSource) GetState() map[string]string {
	return map[string]string{
		"since_id": s.acked.Mark(),
	}
}

// SetState sets the current state of the source.
func (s *LinkedInSource) SetState(state map[string]string) {
	if id, ok := state["since_id"]; ok {
		s.sinceID = id
		// The mark starts where the fetch resumes, so it never goes back.
		s.acked.SetMark(id)
	}
}

// Close closes the LinkedIn source.
func (s *LinkedInSource) Close() error {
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
func (s *LinkedInSource) SetBaseURL(u string) {
	if u != "" {
		s.baseURL = u
	}
}

// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package instagram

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
	"github.com/gsoultan/hermod/pkg/infra/httpclient"
)

// InstagramSource implements the hermod.Source interface for polling Instagram media.
type InstagramSource struct {
	accessToken string
	igUserID    string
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
	mode         string // "media", "comments", "insights"
}

// NewInstagramSource creates a new InstagramSource.
func NewInstagramSource(accessToken, igUserID string, interval time.Duration, mode string) *InstagramSource {
	if interval == 0 {
		interval = 60 * time.Second
	}
	if mode == "" {
		mode = "media"
	}
	return &InstagramSource{
		accessToken: accessToken,
		igUserID:    igUserID,
		interval:    interval,
		mode:        mode,
		client: &http.Client{
			Timeout: 30 * time.Second,
		},
		baseURL: "https://graph.facebook.com/v17.0",
	}
}

// Read returns the next item, polling until there is one.
//
// It loops rather than calling itself after an empty poll: the recursion
// deepened the stack by a frame per empty poll, and kept each poll's deferred
// response close pending, until something finally arrived; a quiet feed
// polled every second held tens of thousands of frames a day.
func (s *InstagramSource) Read(ctx context.Context) (hermod.Message, error) {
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
func (s *InstagramSource) poll(ctx context.Context) (hermod.Message, error) {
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

	var apiURL string
	switch s.mode {
	case "comments":
		// To get comments, we first get the media IDs
		apiURL = fmt.Sprintf("%s/%s/media?access_token=%s&fields=id&limit=5", s.baseURL, s.igUserID, s.accessToken)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
		if err != nil {
			return nil, httpclient.RedactURLError(err)
		}
		resp, err := s.client.Do(req)
		if err != nil {
			return nil, httpclient.RedactURLError(err)
		}
		defer resp.Body.Close()
		var mediaResult struct {
			Data []map[string]any `json:"data"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&mediaResult); err != nil {
			return nil, err
		}
		var allComments []map[string]any
		for _, m := range mediaResult.Data {
			mediaID, _ := m["id"].(string)
			if mediaID == "" {
				continue
			}
			commentURL := fmt.Sprintf("%s/%s/comments?access_token=%s&fields=id,text,timestamp,username&limit=10", s.baseURL, mediaID, s.accessToken)
			req, _ := http.NewRequestWithContext(ctx, http.MethodGet, commentURL, nil)
			resp, err := s.client.Do(req)
			if err == nil {
				var commentResult struct {
					Data []map[string]any `json:"data"`
				}
				if json.NewDecoder(resp.Body).Decode(&commentResult) == nil {
					for _, c := range commentResult.Data {
						c["media_id"] = mediaID
						allComments = append(allComments, c)
					}
				}
				resp.Body.Close()
			}
		}
		return s.processItems(ctx, allComments)

	case "insights":
		// Get user insights
		apiURL = fmt.Sprintf("%s/%s/insights?access_token=%s&metric=impressions,reach,profile_views&period=day", s.baseURL, s.igUserID, s.accessToken)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
		if err != nil {
			return nil, httpclient.RedactURLError(err)
		}
		resp, err := s.client.Do(req)
		if err != nil {
			return nil, httpclient.RedactURLError(err)
		}
		defer resp.Body.Close()
		var insightResult struct {
			Data []map[string]any `json:"data"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&insightResult); err != nil {
			return nil, err
		}
		return s.processItems(ctx, insightResult.Data)

	default:
		apiURL = fmt.Sprintf("%s/%s/media?access_token=%s&fields=id,caption,media_type,media_url,permalink,timestamp,username&limit=20", s.baseURL, s.igUserID, s.accessToken)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, httpclient.RedactURLError(err)
	}

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, httpclient.RedactURLError(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		var errRes map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&errRes)
		return nil, fmt.Errorf("instagram api returned status %d: %v", resp.StatusCode, errRes["error"])
	}

	var result struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}

	return s.processItems(ctx, result.Data)
}

func (s *InstagramSource) processItems(ctx context.Context, data []map[string]any) (hermod.Message, error) {
	var filtered []map[string]any
	foundSince := false
	for _, item := range data {
		if s.sinceID != "" && item["id"] == s.sinceID {
			foundSince = true
			break
		}
		filtered = append(filtered, item)
	}

	if len(filtered) == 0 && (s.sinceID == "" || foundSince) {
		return nil, errNothingNew
	}

	// Reverse to process oldest first among the new items.
	for i, j := 0, len(filtered)-1; i < j; i, j = i+1, j-1 {
		filtered[i], filtered[j] = filtered[j], filtered[i]
	}

	s.items = filtered
	if len(data) > 0 {
		// Keep the cursor when the API leaves the field out, rather than
		// panicking, or starting the feed over and redelivering it.
		if cursor, ok := data[0]["id"].(string); ok && cursor != "" {
			s.sinceID = cursor
		}
	}

	item := s.items[0]
	s.currentIndex = 1
	return s.messageFromData(item), nil
}

func (s *InstagramSource) messageFromData(data map[string]any) hermod.Message {
	msg := message.AcquireMessage()
	if id, ok := data["id"].(string); ok {
		msg.SetID(id)
		// The item's own position in the feed: the cursor this message
		// represents, recorded so the mark can only pass it once it is acked.
		s.acked.Emitted(id, id)
	}
	msg.SetOperation(hermod.OpCreate)
	msg.SetMetadata("source", "instagram")
	msg.SetMetadata("ig_user_id", s.igUserID)
	msg.SetMetadata("mode", s.mode)

	for k, v := range data {
		msg.SetData(k, v)
	}

	if caption, ok := data["caption"].(string); ok {
		msg.SetPayload([]byte(caption))
	} else if text, ok := data["text"].(string); ok {
		msg.SetPayload([]byte(text))
	} else if name, ok := data["name"].(string); ok {
		msg.SetPayload([]byte(name))
	}

	return msg
}

// Ack acknowledges a message.
func (s *InstagramSource) Ack(ctx context.Context, msg hermod.Message) error {
	if msg != nil {
		s.acked.Ack(msg.ID())
	}
	return nil
}

// Ping checks the connection to Instagram.
func (s *InstagramSource) Ping(ctx context.Context) error {
	apiURL := fmt.Sprintf("%s/%s?access_token=%s&fields=id,username", s.baseURL, s.igUserID, s.accessToken)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return httpclient.RedactURLError(err)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return httpclient.RedactURLError(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("instagram token or ig_user_id invalid: %d", resp.StatusCode)
	}
	return nil
}

// GetState returns the current state of the source.
func (s *InstagramSource) GetState() map[string]string {
	return map[string]string{
		"since_id": s.acked.Mark(),
	}
}

// SetState sets the current state of the source.
func (s *InstagramSource) SetState(state map[string]string) {
	if id, ok := state["since_id"]; ok {
		s.sinceID = id
		// The mark starts where the fetch resumes, so it never goes back.
		s.acked.SetMark(id)
	}
}

// Close closes the Instagram source.
func (s *InstagramSource) Close() error {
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
func (s *InstagramSource) SetBaseURL(u string) {
	if u != "" {
		s.baseURL = u
	}
}

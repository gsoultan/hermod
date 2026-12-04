// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package facebook

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/message"
	"github.com/gsoultan/hermod/pkg/infra/ackwatermark"
	"github.com/gsoultan/hermod/pkg/infra/httpclient"
)

// FacebookSource implements the hermod.Source interface for polling Facebook Page feed.
type FacebookSource struct {
	accessToken string
	pageID      string
	interval    time.Duration
	since       string
	// acked is the cursor that may be persisted. since above is taken
	// from the newest item of a page, so it only becomes safe once every
	// item in that page has been acknowledged.
	acked        ackwatermark.Tracker // Unix timestamp
	client       *http.Client
	items        []map[string]any
	currentIndex int
	lastPoll     time.Time
	baseURL      string
	mode         string // "feed", "comments", "insights"
}

// NewFacebookSource creates a new FacebookSource.
func NewFacebookSource(accessToken, pageID string, interval time.Duration, mode string) *FacebookSource {
	if interval == 0 {
		interval = 60 * time.Second
	}
	if mode == "" {
		mode = "feed"
	}
	return &FacebookSource{
		accessToken: accessToken,
		pageID:      pageID,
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
func (s *FacebookSource) Read(ctx context.Context) (hermod.Message, error) {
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
func (s *FacebookSource) poll(ctx context.Context) (hermod.Message, error) {
	if s.currentIndex < len(s.items) {
		item := s.items[s.currentIndex]
		s.currentIndex++
		return s.emit(item, s.currentIndex == len(s.items)), nil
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
		// Get comments for recent posts
		apiURL = fmt.Sprintf("%s/%s/feed?access_token=%s&fields=id&limit=5", s.baseURL, s.pageID, s.accessToken)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
		if err != nil {
			return nil, httpclient.RedactURLError(err)
		}
		resp, err := s.client.Do(req)
		if err != nil {
			return nil, httpclient.RedactURLError(err)
		}
		defer resp.Body.Close()
		var feedResult struct {
			Data []map[string]any `json:"data"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&feedResult); err != nil {
			return nil, err
		}
		var allComments []map[string]any
		for _, post := range feedResult.Data {
			postID, _ := post["id"].(string)
			if postID == "" {
				continue
			}
			commentURL := fmt.Sprintf("%s/%s/comments?access_token=%s&fields=id,message,created_time,from&limit=10", s.baseURL, postID, s.accessToken)
			req, _ := http.NewRequestWithContext(ctx, http.MethodGet, commentURL, nil)
			resp, err := s.client.Do(req)
			if err == nil {
				var commentResult struct {
					Data []map[string]any `json:"data"`
				}
				if json.NewDecoder(resp.Body).Decode(&commentResult) == nil {
					for _, c := range commentResult.Data {
						c["post_id"] = postID
						allComments = append(allComments, c)
					}
				}
				resp.Body.Close()
			}
		}
		return s.processItems(ctx, allComments)

	case "insights":
		// Page insights
		apiURL = fmt.Sprintf("%s/%s/insights?access_token=%s&metric=page_impressions,page_engaged_users,page_views_total&period=day", s.baseURL, s.pageID, s.accessToken)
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
		apiURL = fmt.Sprintf("%s/%s/feed?access_token=%s&limit=25", s.baseURL, s.pageID, s.accessToken)
		if s.since != "" {
			apiURL = fmt.Sprintf("%s&since=%s", apiURL, s.since)
		}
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
		return nil, fmt.Errorf("facebook api returned status %d: %v", resp.StatusCode, errRes["error"])
	}

	var result struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}

	return s.processItems(ctx, result.Data)
}

func (s *FacebookSource) processItems(ctx context.Context, data []map[string]any) (hermod.Message, error) {
	if len(data) == 0 {
		return nil, errNothingNew
	}

	s.items = data

	if s.mode == "feed" {
		if newest, ok := s.items[0]["created_time"].(string); ok {
			t, err := time.Parse(time.RFC3339, newest)
			if err == nil {
				s.since = strconv.FormatInt(t.Unix(), 10)
			}
		}
	}

	item := s.items[0]
	s.currentIndex = 1
	return s.emit(item, len(s.items) == 1), nil
}

// emit builds the message and records what it means for the stored cursor.
//
// Only the page's final item carries the page's watermark. `since` is taken
// from the newest item of the page, so storing it after the first
// acknowledgement would say the whole page was consumed and lose the rest.
func (s *FacebookSource) emit(data map[string]any, last bool) hermod.Message {
	msg := s.messageFromData(data)
	cursor := ""
	if last {
		cursor = s.since
	}
	s.acked.Emitted(msg.ID(), cursor)
	return msg
}

func (s *FacebookSource) messageFromData(data map[string]any) hermod.Message {
	msg := message.AcquireMessage()
	if id, ok := data["id"].(string); ok {
		msg.SetID(id)
	}
	msg.SetOperation(hermod.OpCreate)
	msg.SetMetadata("source", "facebook")
	msg.SetMetadata("page_id", s.pageID)
	msg.SetMetadata("mode", s.mode)

	for k, v := range data {
		msg.SetData(k, v)
	}

	if text, ok := data["message"].(string); ok {
		msg.SetPayload([]byte(text))
	} else if story, ok := data["story"].(string); ok {
		msg.SetPayload([]byte(story))
	} else if name, ok := data["name"].(string); ok {
		msg.SetPayload([]byte(name))
	}

	return msg
}

// Ack acknowledges a message.
func (s *FacebookSource) Ack(ctx context.Context, msg hermod.Message) error {
	if msg != nil {
		s.acked.Ack(msg.ID())
	}
	return nil
}

// Ping checks the connection to Facebook.
func (s *FacebookSource) Ping(ctx context.Context) error {
	apiURL := fmt.Sprintf("%s/%s?access_token=%s&fields=id,name", s.baseURL, s.pageID, s.accessToken)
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
		return fmt.Errorf("facebook token or page_id invalid: %d", resp.StatusCode)
	}
	return nil
}

// GetState returns the current state of the source.
func (s *FacebookSource) GetState() map[string]string {
	return map[string]string{
		"since": s.acked.Mark(),
	}
}

// SetState sets the current state of the source.
func (s *FacebookSource) SetState(state map[string]string) {
	if since, ok := state["since"]; ok {
		s.since = since
		// The mark starts where the fetch resumes, so it never goes back.
		s.acked.SetMark(since)
	}
}

// Close closes the Facebook source.
func (s *FacebookSource) Close() error {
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
func (s *FacebookSource) SetBaseURL(u string) {
	if u != "" {
		s.baseURL = u
	}
}

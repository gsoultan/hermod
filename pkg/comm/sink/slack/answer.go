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
	"io"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/infra/httpclient"
)

var _ hermod.AnsweringSink = (*SlackSink)(nil)

// sendEventType names the Slack metadata a continuing send carries.
const sendEventType = "hermod_send"

// searchDepth is how many of the channel's latest messages are searched for
// a send whose outcome is unknown. A retry follows within seconds, so the
// message, if it was posted, is among them unless the channel is very busy.
const searchDepth = 100

// maxDoubts bounds the sends held in doubt. Past it, a send whose answer
// never came is not retried at all.
const maxDoubts = 1024

// doubtTTL is how long a send stays in doubt: longer than any retry
// schedule, after which a record that was never retried is let go.
const doubtTTL = 30 * time.Minute

// postedMessage is what Slack created.
type postedMessage struct {
	Channel string
	TS      string
}

// WriteAnswer is Write that also returns the message Slack created: its ts
// (what chat.update and replies in its thread need) and channel. It
// implements hermod.AnsweringSink, for a sink node that continues after its
// write.
//
// Through the bot API the message carries Slack metadata with a key made from
// the record's id. When a send goes out and no answer comes back, the key is
// held in doubt and the error is returned for the engine to retry; the retry
// first searches the channel for a message with that key and, finding one,
// answers with it instead of posting again. The search needs the
// channels:history scope (groups:history for a private channel); without it,
// or for a record with no id, an unanswered send is not retried and takes the
// step's Failed output as "unknown". A webhook cannot be searched, so the same
// holds for every webhook send.
func (s *SlackSink) WriteAnswer(ctx context.Context, msg hermod.Message) (map[string]any, error) {
	if msg == nil {
		return nil, nil
	}
	text, err := s.text(msg)
	if err != nil || text == "" {
		return nil, err
	}
	if s.webhookURL != "" {
		if err := s.sendWebhook(ctx, text); err != nil {
			return nil, unansweredIsUnknown(err)
		}
		return nil, nil
	}
	if s.token == "" || s.channelID == "" {
		return nil, errors.New("slack sink not configured: missing webhook_url or token/channel_id")
	}
	return s.postOnce(ctx, msg.ID(), text)
}

// postOnce posts text through the bot API at most once for key: a key held
// in doubt is searched for first (see WriteAnswer).
func (s *SlackSink) postOnce(ctx context.Context, key, text string) (map[string]any, error) {
	if key != "" && s.inDoubt.has(key) {
		found, err := s.findSent(ctx, key)
		if err != nil {
			return nil, hermod.OutcomeUnknown(fmt.Errorf("an earlier attempt went unanswered and the channel could not be searched for it: %w", err))
		}
		if found != nil {
			s.inDoubt.drop(key)
			return found.answer(), nil
		}
	}

	var posted postedMessage
	err := s.postMessage(ctx, s.channelID, "", text, key, &posted)
	switch {
	case err == nil:
		s.inDoubt.drop(key)
		return posted.answer(), nil
	case key == "" || !httpclient.SentButUnanswered(err):
		return nil, err
	case !s.inDoubt.add(key):
		return nil, hermod.OutcomeUnknown(err)
	default:
		return nil, err
	}
}

// AnswerField is where the answer goes when the workflow names no field.
func (s *SlackSink) AnswerField() string { return "sent" }

func (p *postedMessage) answer() map[string]any {
	return map[string]any{"ts": p.TS, "channel": p.Channel}
}

// unansweredIsUnknown marks a send that went out and got no answer: it may
// have been posted, and nothing can tell.
func unansweredIsUnknown(err error) error {
	if httpclient.SentButUnanswered(err) {
		return hermod.OutcomeUnknown(err)
	}
	return err
}

func sendMetadata(key string) map[string]any {
	return map[string]any{
		"event_type":    sendEventType,
		"event_payload": map[string]string{"key": key},
	}
}

// findSent searches the channel's latest messages for the send with key.
func (s *SlackSink) findSent(ctx context.Context, key string) (*postedMessage, error) {
	q := url.Values{
		"channel":              {s.channelID},
		"limit":                {strconv.Itoa(searchDepth)},
		"include_all_metadata": {"true"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.baseURL+"/conversations.history?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+s.token)
	resp, err := httpclient.DataClient.Do(req)
	if err != nil {
		return nil, httpclient.RedactURLError(err)
	}
	defer func() { _ = resp.Body.Close() }()

	var history struct {
		OK       bool   `json:"ok"`
		Error    string `json:"error"`
		Messages []struct {
			TS       string `json:"ts"`
			Metadata struct {
				EventType    string `json:"event_type"`
				EventPayload struct {
					Key string `json:"key"`
				} `json:"event_payload"`
			} `json:"metadata"`
		} `json:"messages"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&history); err != nil {
		return nil, fmt.Errorf("slack: unreadable channel history: %w", err)
	}
	if !history.OK {
		return nil, fmt.Errorf("slack api error: %s", history.Error)
	}
	for _, m := range history.Messages {
		if m.Metadata.EventType == sendEventType && m.Metadata.EventPayload.Key == key {
			return &postedMessage{Channel: s.channelID, TS: m.TS}, nil
		}
	}
	return nil, nil
}

// doubts is a bounded set of send keys whose outcome is unknown, each kept
// for doubtTTL. The zero value is ready to use.
type doubts struct {
	mu   sync.Mutex
	keys map[string]time.Time
}

func (d *doubts) has(key string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	since, ok := d.keys[key]
	return ok && time.Since(since) < doubtTTL
}

// add holds key in doubt, and reports false when the set is full of keys
// that have not yet expired.
func (d *doubts) add(key string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.keys == nil {
		d.keys = make(map[string]time.Time)
	}
	if _, ok := d.keys[key]; !ok && len(d.keys) >= maxDoubts {
		for k, since := range d.keys {
			if time.Since(since) >= doubtTTL {
				delete(d.keys, k)
			}
		}
		if len(d.keys) >= maxDoubts {
			return false
		}
	}
	d.keys[key] = time.Now()
	return true
}

func (d *doubts) drop(key string) {
	if key == "" {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.keys, key)
}

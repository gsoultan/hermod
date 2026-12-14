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
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/infra/httpclient"
)

var _ hermod.AnsweringSink = (*DiscordSink)(nil)

// sentMessage is the part of the message Discord created worth passing on.
type sentMessage struct {
	ID        string `json:"id"`
	ChannelID string `json:"channel_id"`
}

// maxAnswerBytes bounds the created message read back: Discord returns the
// whole message, embeds included.
const maxAnswerBytes = 1 << 20

// WriteAnswer is Write that also returns the message Discord created. It
// implements hermod.AnsweringSink, for a sink node that continues after its
// write.
//
// Through the bot API the send carries a nonce made from the record's id,
// which Discord enforces: a retry of the same record returns the first
// message instead of posting a second. A webhook takes no nonce, so a webhook
// send that went out and got no answer is not retried; it takes the step's
// Failed output as "unknown".
func (s *DiscordSink) WriteAnswer(ctx context.Context, msg hermod.Message) (map[string]any, error) {
	var sent sentMessage
	if err := s.write(ctx, msg, &sent); err != nil {
		if s.webhookURL != "" && httpclient.SentButUnanswered(err) {
			return nil, hermod.OutcomeUnknown(err)
		}
		return nil, err
	}
	if sent.ID == "" {
		return nil, nil
	}
	return map[string]any{"message_id": sent.ID, "channel_id": sent.ChannelID}, nil
}

// AnswerField is where the answer goes when the workflow names no field.
func (s *DiscordSink) AnswerField() string { return "sent" }

// nonceFor is the nonce a continuing send carries: at most 25 characters,
// the same for every attempt at one record. A plain write, or a record with
// no id, carries none.
func nonceFor(msg hermod.Message, out *sentMessage) string {
	if out == nil || msg.ID() == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(msg.ID()))
	return hex.EncodeToString(sum[:])[:25]
}

// withWait asks a webhook to answer with the message it created.
func withWait(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	q := u.Query()
	q.Set("wait", "true")
	u.RawQuery = q.Encode()
	return u.String()
}

// readSent reads the created message into out, when one was asked for. The
// message is posted by then, so an answer that cannot be read leaves out
// empty rather than failing the send: a retry would post it again.
func readSent(resp *http.Response, out *sentMessage) error {
	if out != nil {
		_ = json.NewDecoder(io.LimitReader(resp.Body, maxAnswerBytes)).Decode(out)
	}
	return nil
}

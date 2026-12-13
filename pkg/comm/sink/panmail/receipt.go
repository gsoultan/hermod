// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package panmail

import (
	"context"

	"github.com/gsoultan/hermod"
)

// Receipt is what the gateway answered one send with. MessageID is the handle
// every later webhook, status call and analytics page is keyed by, so a step
// that sends and carries on passes it downstream — into a table, say — next
// to the row that caused it.
type Receipt struct {
	Channel   Channel
	MessageID string

	// Status is an email's status at acceptance, or a bulk WhatsApp send's
	// broadcast state. Blank when the gateway gave none.
	Status string

	// Duplicate is the gateway answering with an earlier send of the same
	// idempotency key: nothing new went out, and this is the first send's id.
	Duplicate bool

	// Suppressed is the local idempotency claim already being held, so the
	// gateway was not asked at all and there is no id to report.
	Suppressed bool

	// Deliveries is one entry per device or number, as far as the gateway
	// knew when it answered. Email has none.
	Deliveries []Delivery
}

// Delivery is one target of a push, a WhatsApp send or a Telegram send.
type Delivery struct {
	ID           string
	Target       string // a shortened token, a number, or a chat id
	Platform     string
	Outcome      string
	Status       string
	ErrorCode    string
	ErrorMessage string

	// ProviderMessageID is the message's id at the provider once sent, such
	// as Telegram's message id in its chat. Blank when there is none yet.
	ProviderMessageID string
}

// Fields is the receipt as plain values, for a message's data: strings,
// bools and slices of maps, which every sink downstream can store.
func (r Receipt) Fields() map[string]any {
	deliveries := make([]any, 0, len(r.Deliveries))
	for _, d := range r.Deliveries {
		deliveries = append(deliveries, map[string]any{
			"id": d.ID, "target": d.Target, "platform": d.Platform, "outcome": d.Outcome,
			"status": d.Status, "error_code": d.ErrorCode, "error_message": d.ErrorMessage,
			"provider_message_id": d.ProviderMessageID,
		})
	}
	channel := r.Channel
	if channel == "" {
		channel = ChannelEmail
	}
	return map[string]any{
		"channel":    string(channel),
		"message_id": r.MessageID,
		"status":     r.Status,
		"duplicate":  r.Duplicate,
		"suppressed": r.Suppressed,
		"deliveries": deliveries,
	}
}

// WriteAnswer is Send with the receipt as Fields: what a sink node that
// continues after its write passes on to the steps after it. It implements
// hermod.AnsweringSink.
func (s *Sink) WriteAnswer(ctx context.Context, msg hermod.Message) (map[string]any, error) {
	receipt, err := s.Send(ctx, msg)
	if err != nil {
		return nil, err
	}
	return receipt.Fields(), nil
}

// AnswerField is where the answer goes when the workflow names no field.
func (s *Sink) AnswerField() string { return "sent" }

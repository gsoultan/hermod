// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package mqtt

import (
	"context"

	paho "github.com/eclipse/paho.mqtt.golang"

	"github.com/gsoultan/hermod"
)

var _ hermod.AnsweringSink = (*Sink)(nil)

// WriteAnswer publishes msg as Write does and returns topic and qos, and at
// QoS 1 or 2 the message_id the broker acknowledged. At QoS 0 nothing is
// acknowledged, so there is no id. It implements hermod.AnsweringSink, for a
// sink node that continues after its write.
func (s *Sink) WriteAnswer(ctx context.Context, msg hermod.Message) (map[string]any, error) {
	return hermod.WriteReporting(ctx, msg, s.Write)
}

// AnswerField is where the answer goes when the workflow names no field.
func (s *Sink) AnswerField() string { return "published" }

// report records the publish in the write's answer slot, when there is one.
func (s *Sink) report(ctx context.Context, token paho.Token) {
	answer := hermod.AnswerTo(ctx)
	if answer == nil {
		return
	}
	answer.Set("topic", s.topic)
	answer.Set("qos", int(s.qos))
	if acked, ok := token.(interface{ MessageID() uint16 }); ok && s.qos > 0 {
		answer.Set("message_id", int(acked.MessageID()))
	}
}

// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package redis

import (
	"context"
	"fmt"

	"github.com/gsoultan/hermod"
)

var _ hermod.AnsweringSink = (*RedisSink)(nil)

// WriteAnswer publishes msg as Write does and returns the stream, the entry
// id Redis gave it, and duplicate: true when the record's id was seen within
// the idempotency window, so nothing was added and there is no id. It
// implements hermod.AnsweringSink, for a sink node that continues after its
// write.
func (s *RedisSink) WriteAnswer(ctx context.Context, msg hermod.Message) (map[string]any, error) {
	return hermod.WriteReporting(ctx, msg, s.Write)
}

// AnswerField is where the answer goes when the workflow names no field.
func (s *RedisSink) AnswerField() string { return "published" }

// report records the publish in the write's answer slot, when there is one.
func (s *RedisSink) report(ctx context.Context, entry any, duplicate bool) {
	answer := hermod.AnswerTo(ctx)
	if answer == nil {
		return
	}
	answer.Set("stream", s.stream)
	answer.Set("duplicate", duplicate)
	switch id := entry.(type) {
	case nil:
	case string:
		answer.Set("id", id)
	case []byte:
		answer.Set("id", string(id))
	default:
		answer.Set("id", fmt.Sprint(id))
	}
}

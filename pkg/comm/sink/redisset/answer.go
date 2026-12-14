// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package redisset

import (
	"context"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/infra/rediskv"
)

var _ hermod.AnsweringSink = (*RedisSetSink)(nil)

// WriteAnswer writes msg as Write does and returns key, the key it wrote,
// and written, how many keys the write touched. It implements
// hermod.AnsweringSink, for a sink node that continues after its write.
func (s *RedisSetSink) WriteAnswer(ctx context.Context, msg hermod.Message) (map[string]any, error) {
	return hermod.WriteReporting(ctx, msg, s.Write)
}

// AnswerField is where the answer goes when the workflow names no field.
func (s *RedisSetSink) AnswerField() string { return "published" }

// report records the write in the answer slot, when there is one. A batch of
// several names only its count: which key is "the" key would be a guess.
func report(ctx context.Context, ops []rediskv.Op) {
	answer := hermod.AnswerTo(ctx)
	if answer == nil {
		return
	}
	answer.Add("written", int64(len(ops)))
	if len(ops) == 1 {
		answer.Set("key", ops[0].Key)
	}
}

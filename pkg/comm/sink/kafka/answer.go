// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package kafka

import (
	"context"

	"github.com/gsoultan/hermod"
	"github.com/twmb/franz-go/pkg/kgo"
)

// WriteAnswer writes msg as Write does and returns where the broker put the
// record: topic, partition and offset. It implements hermod.AnsweringSink,
// for a sink node that continues after its write.
func (s *KafkaSink) WriteAnswer(ctx context.Context, msg hermod.Message) (map[string]any, error) {
	return hermod.WriteReporting(ctx, msg, s.Write)
}

// AnswerField is where the answer goes when the workflow names no field.
func (s *KafkaSink) AnswerField() string { return "published" }

// reportLanding records the last acknowledged record's position. franz-go
// fills Partition and Offset in once the broker acknowledges a record.
func reportLanding(ctx context.Context, recs []*kgo.Record) {
	answer := hermod.AnswerTo(ctx)
	if answer == nil || len(recs) == 0 {
		return
	}
	last := recs[len(recs)-1]
	answer.Set("topic", last.Topic)
	answer.Set("partition", last.Partition)
	answer.Set("offset", last.Offset)
}

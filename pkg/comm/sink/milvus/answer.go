// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package milvus

import (
	"context"

	"github.com/gsoultan/hermod"
	"github.com/milvus-io/milvus-sdk-go/v2/entity"
)

var _ hermod.AnsweringSink = (*Sink)(nil)

// WriteAnswer writes msg as Write does and returns the primary key Milvus
// stored (id) and the count it inserted. It implements hermod.AnsweringSink,
// for a sink node that continues after its write.
func (s *Sink) WriteAnswer(ctx context.Context, msg hermod.Message) (map[string]any, error) {
	return hermod.WriteReporting(ctx, msg, s.Write)
}

// AnswerField is where the answer goes when the workflow names no field.
func (s *Sink) AnswerField() string { return "vector" }

// reportKeys records the keys Insert returned in the write's answer slot.
func reportKeys(ctx context.Context, keys entity.Column) {
	answer := hermod.AnswerTo(ctx)
	if answer == nil || keys == nil {
		return
	}
	n := keys.Len()
	answer.Add("inserted", int64(n))
	if n == 0 {
		return
	}
	if id, err := keys.Get(n - 1); err == nil {
		answer.Set("id", id)
	}
}

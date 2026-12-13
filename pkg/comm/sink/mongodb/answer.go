// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package mongodb

import (
	"context"

	"github.com/gsoultan/hermod"
)

var _ hermod.AnsweringSink = (*MongoDBSink)(nil)

// WriteAnswer writes msg as Write does and returns what MongoDB reported: the
// document's _id (id) and the counts matched, modified, upserted and deleted.
// It implements hermod.AnsweringSink, for a sink node that continues after
// its write.
func (s *MongoDBSink) WriteAnswer(ctx context.Context, msg hermod.Message) (map[string]any, error) {
	return hermod.WriteReporting(ctx, msg, s.Write)
}

// AnswerField is where the answer goes when the workflow names no field.
func (s *MongoDBSink) AnswerField() string { return "document" }

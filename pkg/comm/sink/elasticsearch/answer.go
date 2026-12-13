// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package elasticsearch

import (
	"context"
	"encoding/json"

	"github.com/elastic/go-elasticsearch/v8/esapi"
	"github.com/gsoultan/hermod"
)

var _ hermod.AnsweringSink = (*ElasticsearchSink)(nil)

// WriteAnswer writes msg as Write does and returns the cluster's reply about
// the document: id, index, version and result ("created", "updated",
// "deleted" or "noop"). It implements hermod.AnsweringSink, for a sink node
// that continues after its write.
func (s *ElasticsearchSink) WriteAnswer(ctx context.Context, msg hermod.Message) (map[string]any, error) {
	return hermod.WriteReporting(ctx, msg, s.Write)
}

// AnswerField is where the answer goes when the workflow names no field.
func (s *ElasticsearchSink) AnswerField() string { return "document" }

// documentReply is the part of an index or delete reply worth passing on.
type documentReply struct {
	ID      string `json:"_id"`
	Index   string `json:"_index"`
	Version int64  `json:"_version"`
	Result  string `json:"result"`
}

// reportReply decodes the reply into the write's answer slot. It reads the
// body only when someone asked for the answer, and a reply it cannot decode
// reports nothing: the cluster accepted the write either way.
func reportReply(ctx context.Context, res *esapi.Response) {
	answer := hermod.AnswerTo(ctx)
	if answer == nil {
		return
	}
	var reply documentReply
	if json.NewDecoder(res.Body).Decode(&reply) != nil {
		return
	}
	answer.Set("id", reply.ID)
	answer.Set("index", reply.Index)
	answer.Set("version", reply.Version)
	answer.Set("result", reply.Result)
}

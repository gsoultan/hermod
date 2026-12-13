// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package pinecone

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/gsoultan/hermod"
)

// WriteAnswer writes msg as Write does and returns the id of the vector
// written and the count Pinecone reports it upserted. It implements
// hermod.AnsweringSink, for a sink node that continues after its write.
func (s *Sink) WriteAnswer(ctx context.Context, msg hermod.Message) (map[string]any, error) {
	return hermod.WriteReporting(ctx, msg, s.Write)
}

// AnswerField is where the answer goes when the workflow names no field.
func (s *Sink) AnswerField() string { return "vector" }

// reportUpsert records the upsert reply in the write's answer slot. The body
// is read only when someone asked; an undecodable reply still reports the id.
func reportUpsert(ctx context.Context, resp *http.Response, id string) {
	answer := hermod.AnswerTo(ctx)
	if answer == nil {
		return
	}
	answer.Set("id", id)
	var reply struct {
		UpsertedCount int64 `json:"upsertedCount"`
	}
	if json.NewDecoder(resp.Body).Decode(&reply) == nil {
		answer.Set("upserted", reply.UpsertedCount)
	}
}

// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package salesforce

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/gsoultan/hermod"
)

var _ hermod.AnsweringSink = (*SalesforceSink)(nil)

// WriteAnswer writes msg as Write does and returns the record's id, whether it
// was created, and the status_code.
// It implements hermod.AnsweringSink, for a sink node that continues after
// its write.
func (s *SalesforceSink) WriteAnswer(ctx context.Context, msg hermod.Message) (map[string]any, error) {
	return hermod.WriteReporting(ctx, msg, s.Write)
}

// AnswerField is where the answer goes when the workflow names no field.
func (s *SalesforceSink) AnswerField() string { return "record" }

// reportSaved records the reply to a create, update or upsert. A create
// and an upsert that inserts answer 201 with the new id; an update answers
// 204 with no body.
func reportSaved(ctx context.Context, resp *http.Response) {
	answer := hermod.AnswerTo(ctx)
	if answer == nil {
		return
	}
	answer.Set("status_code", resp.StatusCode)
	answer.Set("created", resp.StatusCode == http.StatusCreated)
	var reply struct {
		ID string `json:"id"`
	}
	if json.NewDecoder(resp.Body).Decode(&reply) == nil && reply.ID != "" {
		answer.Set("id", reply.ID)
	}
}

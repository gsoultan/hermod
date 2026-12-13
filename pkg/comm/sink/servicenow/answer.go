// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package servicenow

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/gsoultan/hermod"
)

var _ hermod.AnsweringSink = (*Sink)(nil)

// WriteAnswer writes msg as Write does and returns the record ServiceNow created:
// its sys_id and number.
// It implements hermod.AnsweringSink, for a sink node that continues after
// its write.
func (s *Sink) WriteAnswer(ctx context.Context, msg hermod.Message) (map[string]any, error) {
	return hermod.WriteReporting(ctx, msg, s.Write)
}

// AnswerField is where the answer goes when the workflow names no field.
func (s *Sink) AnswerField() string { return "record" }

// reportRecord records the created record's sys_id and number.
func reportRecord(ctx context.Context, resp *http.Response) {
	answer := hermod.AnswerTo(ctx)
	if answer == nil {
		return
	}
	var reply struct {
		Result struct {
			SysID  string `json:"sys_id"`
			Number string `json:"number"`
		} `json:"result"`
	}
	if json.NewDecoder(resp.Body).Decode(&reply) != nil {
		return
	}
	answer.Set("sys_id", reply.Result.SysID)
	if reply.Result.Number != "" {
		answer.Set("number", reply.Result.Number)
	}
}

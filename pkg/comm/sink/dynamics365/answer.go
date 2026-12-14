// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package dynamics365

import (
	"context"
	"net/http"
	"strings"

	"github.com/gsoultan/hermod"
)

var _ hermod.AnsweringSink = (*Sink)(nil)

// WriteAnswer writes msg as Write does and returns the record's id, read from the
// OData-EntityId header, and the status_code.
// It implements hermod.AnsweringSink, for a sink node that continues after
// its write.
func (s *Sink) WriteAnswer(ctx context.Context, msg hermod.Message) (map[string]any, error) {
	return hermod.WriteReporting(ctx, msg, s.Write)
}

// AnswerField is where the answer goes when the workflow names no field.
func (s *Sink) AnswerField() string { return "record" }

// reportEntity records the status and the id at the end of OData-EntityId,
// which names the record as .../entityset(id).
func reportEntity(ctx context.Context, resp *http.Response) {
	answer := hermod.AnswerTo(ctx)
	if answer == nil {
		return
	}
	answer.Set("status_code", resp.StatusCode)
	ref := resp.Header.Get("OData-EntityId")
	open, end := strings.LastIndexByte(ref, '('), strings.LastIndexByte(ref, ')')
	if open >= 0 && end > open {
		answer.Set("id", ref[open+1:end])
	}
}

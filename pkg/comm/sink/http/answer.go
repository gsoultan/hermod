// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package http

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/gsoultan/hermod"
)

// maxAnswerBody caps how much of a reply is read into the answer. The answer
// travels with the message through every step after the sink, so an
// unbounded reply would multiply its size by the rest of the workflow.
const maxAnswerBody = 64 << 10

var _ hermod.AnsweringSink = (*HttpSink)(nil)

// WriteAnswer writes msg as Write does and returns the receiver's reply:
// status_code, and body, decoded when the reply is JSON and text otherwise,
// read up to maxAnswerBody. It implements hermod.AnsweringSink, for a sink
// node that continues after its write.
func (s *HttpSink) WriteAnswer(ctx context.Context, msg hermod.Message) (map[string]any, error) {
	return hermod.WriteReporting(ctx, msg, s.Write)
}

// AnswerField is where the answer goes when the workflow names no field.
func (s *HttpSink) AnswerField() string { return "response" }

// reportResponse records a 2xx reply in the write's answer slot. The body is
// read only when someone asked for the answer.
func reportResponse(ctx context.Context, resp *http.Response) {
	answer := hermod.AnswerTo(ctx)
	if answer == nil {
		return
	}
	answer.Set("status_code", resp.StatusCode)
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswerBody))
	if err != nil || len(raw) == 0 {
		return
	}
	if isJSON(resp.Header.Get("Content-Type")) {
		var body any
		if json.Unmarshal(raw, &body) == nil {
			answer.Set("body", body)
			return
		}
	}
	answer.Set("body", string(raw))
}

func isJSON(contentType string) bool {
	media, _, err := mime.ParseMediaType(contentType)
	return err == nil && (media == "application/json" || strings.HasSuffix(media, "+json"))
}

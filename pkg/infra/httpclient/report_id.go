// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package httpclient

import (
	"context"
	"encoding/json"
	"io"
	"net/http"

	"github.com/gsoultan/hermod"
)

// maxReplyForAnswer caps how much of a reply ReportID reads. A reply that
// names what was created is small; anything larger is not worth buffering.
const maxReplyForAnswer = 64 << 10

// ReportID reads the JSON reply of a successful write and records the value
// at path under field in the write's answer slot: the id a destination
// assigned to what was just created. It reads nothing when no answer was
// asked for, and records nothing when the reply has no such value.
func ReportID(ctx context.Context, resp *http.Response, field string, path ...string) {
	answer := hermod.AnswerTo(ctx)
	if answer == nil || resp == nil || resp.Body == nil {
		return
	}
	var reply any
	if json.NewDecoder(io.LimitReader(resp.Body, maxReplyForAnswer)).Decode(&reply) != nil {
		return
	}
	for _, key := range path {
		obj, ok := reply.(map[string]any)
		if !ok {
			return
		}
		reply = obj[key]
	}
	if reply != nil {
		answer.Set(field, reply)
	}
}

// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package file

import (
	"context"

	"github.com/gsoultan/hermod"
)

var _ hermod.AnsweringSink = (*FileSink)(nil)

// WriteAnswer writes msg as Write does and returns the path written and the size
// of what was appended.
// It implements hermod.AnsweringSink, for a sink node that continues after
// its write.
func (s *FileSink) WriteAnswer(ctx context.Context, msg hermod.Message) (map[string]any, error) {
	return hermod.WriteReporting(ctx, msg, s.Write)
}

// AnswerField is where the answer goes when the workflow names no field.
func (s *FileSink) AnswerField() string { return "stored" }

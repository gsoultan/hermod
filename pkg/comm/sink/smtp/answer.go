// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package smtp

import (
	"context"

	"github.com/gsoultan/gsmail"
	"github.com/gsoultan/hermod"
)

var _ hermod.AnsweringSink = (*SmtpSink)(nil)

// WriteAnswer writes msg as Write does and returns the recipients the email
// went to, and duplicate: true when idempotency recognised a resend and
// nothing was sent. It implements hermod.AnsweringSink, for a sink node that
// continues after its write.
func (s *SmtpSink) WriteAnswer(ctx context.Context, msg hermod.Message) (map[string]any, error) {
	return hermod.WriteReporting(ctx, msg, s.Write)
}

// AnswerField is where the answer goes when the workflow names no field.
func (s *SmtpSink) AnswerField() string { return "sent" }

// reportEmail records who the email was addressed to. The recipients are
// copied: the email is the sink's, the answer travels with the message.
func reportEmail(ctx context.Context, email gsmail.Email, duplicate bool) {
	answer := hermod.AnswerTo(ctx)
	if answer == nil {
		return
	}
	answer.Set("recipients", append([]string(nil), email.To...))
	answer.Set("duplicate", duplicate)
}

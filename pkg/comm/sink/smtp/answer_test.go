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

import "testing"

// TestWriteAnswerReportsRecipientsAndDuplicates: the answer names who the
// email went to, and says when an idempotent resend was suppressed, so the
// step after the sink can tell a first send from a replay.
func TestWriteAnswerReportsRecipientsAndDuplicates(t *testing.T) {
	sink := sinkUnderTest(t, &fakeSender{}, newCountingStore())

	first, err := sink.WriteAnswer(t.Context(), testMessage(t))
	if err != nil {
		t.Fatalf("first send: %v", err)
	}
	to, _ := first["recipients"].([]string)
	if len(to) != 1 || to[0] != "to@example.com" || first["duplicate"] != false {
		t.Fatalf("first answer = %v, want recipients [to@example.com] and duplicate false", first)
	}

	again, err := sink.WriteAnswer(t.Context(), testMessage(t))
	if err != nil {
		t.Fatalf("resend: %v", err)
	}
	if again["duplicate"] != true {
		t.Fatalf("resend answer = %v, want duplicate true", again)
	}
}

// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package control

import (
	"testing"

	"github.com/gsoultan/hermod/pkg/comm/message"
)

// The brief tells the person deciding, in words, what they are approving.
func TestApprovalFormCarriesTheBrief(t *testing.T) {
	msg := message.AcquireMessage()
	t.Cleanup(func() { message.ReleaseMessage(msg) })
	msg.SetData("risk_brief", "- Opens port 22 to everyone")

	form := map[string]any{"fields": []any{map[string]any{"name": "reason"}}}
	got := approvalForm(map[string]any{"form": form, "brief": "{{.risk_brief}}"}, msg)
	if got["brief"] != "- Opens port 22 to everyone" || got["fields"] == nil {
		t.Fatalf("form = %v, want the brief beside the fields", got)
	}
	if _, written := form["brief"]; written {
		t.Error("one message's brief was written into the node's own form")
	}

	if got := approvalForm(map[string]any{"form": form}, msg); got["brief"] != nil || got["fields"] == nil {
		t.Errorf("no brief configured: %v", got)
	}
	if got := approvalForm(map[string]any{"brief": "{{.nothing}}"}, msg); got != nil {
		t.Errorf("an empty brief shows nothing: %v", got)
	}
}

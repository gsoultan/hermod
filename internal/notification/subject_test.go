// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package notification

import (
	"strings"
	"testing"

	"github.com/gsoultan/hermod/internal/storage"
)

// Not every alert is about a workflow: a source database holding change log
// nobody reads has no workflow to name. Such an alert passes a Workflow with
// no ID, and must not end in "Workflow: " with nothing after it, or in a link
// to /workflows/ that opens the list instead of the problem.
func TestAlertWithoutAWorkflowNamesNone(t *testing.T) {
	tg := &captureTelegram{}
	tg.start(t)
	ns := testSettings()
	ns.BaseURL = "https://hermod.example.com"
	if err := ns.SendTelegram(t.Context(), "orders-db is holding change log nobody reads", "see the diagnosis", storage.Workflow{}); err != nil {
		t.Fatalf("SendTelegram: %v", err)
	}
	text := tg.sent()["text"]
	if strings.Contains(text, "Workflow:") || strings.Contains(text, "/workflows/") {
		t.Fatalf("an alert about no workflow names one: %q", text)
	}
	if !strings.Contains(text, "see the diagnosis") {
		t.Fatalf("message lost: %q", text)
	}
}

func TestAlertAboutAWorkflowStillNamesIt(t *testing.T) {
	tg := &captureTelegram{}
	tg.start(t)
	ns := testSettings()
	ns.BaseURL = "https://hermod.example.com"
	if err := ns.SendTelegram(t.Context(), "t", "m", storage.Workflow{ID: "wf_1", Name: "Orders"}); err != nil {
		t.Fatalf("SendTelegram: %v", err)
	}
	text := tg.sent()["text"]
	if !strings.Contains(text, "Workflow: Orders") || !strings.Contains(text, "/workflows/wf_1") {
		t.Fatalf("got %q", text)
	}
}

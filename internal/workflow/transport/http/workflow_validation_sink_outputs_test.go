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
	"strings"
	"testing"

	"github.com/gsoultan/hermod/internal/storage"
)

// A sink that does not continue after its write hands the record to the
// background writer and passes it on at once, along every edge: the step on
// its Failed output ran for every record, written or not. The editor only
// draws a sink's outputs while Continue is on, so such edges are left over
// from turning it off. They still run as before; saving says what they do.
func TestEdgesOutOfASinkThatDoesNotContinueAreFlagged(t *testing.T) {
	wf := storage.Workflow{
		Nodes: []storage.WorkflowNode{
			{ID: "on", Type: "sink", Config: map[string]any{"sequential": true, "label": "WhatsApp"}},
			{ID: "off", Type: "sink", Config: map[string]any{"label": "Receipts"}},
			{ID: "t", Type: "transformation"},
		},
		Edges: []storage.WorkflowEdge{
			{ID: "e1", SourceID: "on", TargetID: "t", SourceHandle: "error"},
			{ID: "e2", SourceID: "off", TargetID: "t", SourceHandle: "error"},
		},
	}
	issues := sinkOutputIssues(wf)
	if len(issues) != 1 || issues[0].NodeID != "off" || issues[0].Severity != "warning" ||
		!strings.Contains(issues[0].Message, "Receipts") {
		t.Fatalf("issues %+v; want one warning about Receipts", issues)
	}
}

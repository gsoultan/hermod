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
	"fmt"
	"strings"

	"github.com/gsoultan/hermod/internal/engine/registry/nodes/browser"
	"github.com/gsoultan/hermod/internal/storage"
)

// robotNodeIssues checks the browser robots: what would fail every record is
// an error, and what sends without a person looking is a warning.
func robotNodeIssues(wf storage.Workflow) (issues []ValidationIssue) {
	for _, n := range wf.Nodes {
		if n.Type != browser.NodeType {
			continue
		}
		for _, p := range browser.Check(n.Config) {
			issue := ValidationIssue{
				Severity:       "warning",
				Message:        fmt.Sprintf("Browser robot '%s': %s.", n.ID, p.Message),
				Recommendation: "Open the step and check its settings.",
				NodeID:         n.ID,
			}
			if p.Blocks {
				issue.Severity = "error"
				issue.Recommendation = "Open the step and fill in what is missing; until then every record fails at it."
			}
			issues = append(issues, issue)
		}
		if mode, _ := n.Config["mode"].(string); mode != browser.ModeGoal {
			continue
		}
		str := func(k string) string { s, _ := n.Config[k].(string); return strings.TrimSpace(s) }
		if str("connection") != "" {
			continue // a saved one; aiConnectionIssues checks it
		}
		if str("provider") == "" {
			issues = append(issues, ValidationIssue{
				Severity:       "error",
				Message:        fmt.Sprintf("Browser robot '%s' works towards a goal but has no AI provider.", n.ID),
				Recommendation: "Choose a saved AI connection, or an AI provider and model, in the step's settings, or switch it to fixed steps.",
				NodeID:         n.ID,
			})
			continue
		}
		if issue, bad := apiKeyIssue(n.ID, str("apiKey"), strings.ToLower(str("provider"))); bad {
			issues = append(issues, issue)
		}
	}
	return issues
}

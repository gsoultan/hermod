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

func TestRobotNodeIssues(t *testing.T) {
	steps := []any{
		map[string]any{"action": "goto", "url": "https://erp.example.com/"},
		map[string]any{"action": "click", "selector": "#save", "submit": true},
	}
	for name, tc := range map[string]struct {
		config   map[string]any
		severity string
		want     string
	}{
		"complete":       {map[string]any{"allowedHosts": []any{"erp.example.com"}, "steps": steps}, "", ""},
		"no websites":    {map[string]any{"steps": steps}, "error", "at least one website"},
		"no approval":    {map[string]any{"allowedHosts": []any{"erp.example.com"}, "steps": steps, "requireApproval": false}, "warning", "without asking"},
		"goal, no model": {map[string]any{"mode": "goal", "goal": "g", "startUrl": "https://erp.example.com/", "allowedHosts": []any{"erp.example.com"}}, "error", "no AI provider"},
		"goal, saved connection": {map[string]any{"mode": "goal", "goal": "g", "startUrl": "https://erp.example.com/", "allowedHosts": []any{"erp.example.com"},
			"connection": "Company Claude"}, "", ""},
		"goal, typed key": {map[string]any{"mode": "goal", "goal": "g", "startUrl": "https://erp.example.com/", "allowedHosts": []any{"erp.example.com"},
			"provider": "openai", "apiKey": "sk-typed"}, "warning", "stores its API key"},
	} {
		t.Run(name, func(t *testing.T) {
			issues := robotNodeIssues(storage.Workflow{Nodes: []storage.WorkflowNode{
				{ID: "other", Type: "ai_agent"}, {ID: "r1", Type: "browser_robot", Config: tc.config},
			}})
			if tc.want == "" {
				if len(issues) != 0 {
					t.Fatalf("issues = %+v", issues)
				}
				return
			}
			if len(issues) != 1 || issues[0].Severity != tc.severity || issues[0].NodeID != "r1" || !strings.Contains(issues[0].Message, tc.want) {
				t.Fatalf("issues = %+v", issues)
			}
		})
	}
}

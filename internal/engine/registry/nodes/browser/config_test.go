// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package browser

import (
	"maps"
	"strings"
	"testing"
	"time"
)

func TestConfigSaysWhatIsMissing(t *testing.T) {
	click := map[string]any{"action": "click", "selector": "#a"}
	open := map[string]any{"action": "goto", "url": "https://a.example.com/"}
	for name, tc := range map[string]struct {
		config map[string]any
		want   string
	}{
		"no websites":         {map[string]any{"steps": []any{open}}, "at least one website"},
		"every website":       {map[string]any{"allowedHosts": "*", "steps": []any{open}}, "allowed websites"},
		"no steps":            {map[string]any{"allowedHosts": "a.example.com"}, "at least one step"},
		"no page to start on": {map[string]any{"allowedHosts": "a.example.com", "steps": []any{click}}, "no page to start on"},
		"unknown action":      {map[string]any{"allowedHosts": "a.example.com", "steps": []any{map[string]any{"action": "script"}}}, `action is "script"`},
		"templated selector":  {map[string]any{"allowedHosts": "a.example.com", "steps": []any{open, map[string]any{"action": "click", "selector": "#{{.id}}"}}}, "selector cannot use record fields"},
		"submitting read":     {map[string]any{"allowedHosts": "a.example.com", "steps": []any{open, map[string]any{"action": "read", "selector": "a", "as": "x", "submit": true}}}, "cannot be the one that submits"},
		"read into nothing":   {map[string]any{"allowedHosts": "a.example.com", "steps": []any{open, map[string]any{"action": "read", "selector": "a"}}}, "field to save"},
		"read into report":    {map[string]any{"allowedHosts": "a.example.com", "steps": []any{open, map[string]any{"action": "read", "selector": "a", "as": ReportField}}}, "uses itself"},
		"unknown key":         {map[string]any{"allowedHosts": "a.example.com", "steps": []any{open, map[string]any{"action": "press", "key": "F12"}}}, `the key is "F12"`},
		"no goal":             {map[string]any{"mode": "goal", "allowedHosts": "a.example.com", "startUrl": "https://a.example.com"}, "goal is required"},
		"submit in sign-in":   {map[string]any{"mode": "goal", "goal": "x", "allowedHosts": "a.example.com", "startUrl": "https://a.example.com", "steps": []any{map[string]any{"action": "click", "selector": "a", "submit": true}}}, "sign-in step 1"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := parseConfig(tc.config); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

// Approval is on unless the node says no, and no limit goes past its ceiling.
func TestConfigFailsClosed(t *testing.T) {
	base := map[string]any{"allowedHosts": "a.example.com\n*.b.example.com", "steps": `[{"action":"goto","url":"https://a.example.com/","timeout":9999}]`}
	for name, tc := range map[string]struct {
		set  any
		want bool
	}{"unset": {nil, true}, "empty": {"", true}, "garbage": {0, true}, "off": {false, false}, "off as text": {"false", false}} {
		c := maps.Clone(base)
		c["requireApproval"] = tc.set
		got, err := parseConfig(c)
		if err != nil || got.approve != tc.want {
			t.Errorf("%s: approve = %v, err = %v", name, got.approve, err)
		}
	}
	c := maps.Clone(base)
	maps.Copy(c, map[string]any{"maxSteps": 1e12, "maxTotalTokens": "1e15", "timeout": "99h"})
	got, err := parseConfig(c)
	if err != nil || got.maxTurns != hardMaxTurns || got.maxTotalTokens != hardMaxTotalTokens || got.timeout != hardTimeout || got.steps[0].Wait != hardWait {
		t.Errorf("limits = %d %d %s %s, err = %v", got.maxTurns, got.maxTotalTokens, got.timeout, got.steps[0].Wait, err)
	}
	if len(got.hosts) != 2 {
		t.Errorf("hosts = %v", got.hosts)
	}
	if d, ok := duration(2.5); !ok || d != 2500*time.Millisecond {
		t.Errorf("2.5 seconds reads as %s", d)
	}
}

func TestCheckWarnsBeforeAnythingRuns(t *testing.T) {
	for name, tc := range map[string]struct {
		config map[string]any
		blocks bool
		want   string
	}{
		"secret in the goal": {goalConfig(map[string]any{"goal": "Sign in with {{secret.X}}"}), true, "sent to the model"},
		"start elsewhere":    {goalConfig(map[string]any{"startUrl": "https://other.example.com/"}), true, "not one of the allowed websites"},
		"not an address":     {goalConfig(map[string]any{"startUrl": "erp.example.com"}), true, "start it with https://"},
		"typed password":     {stepsConfig(map[string]any{"steps": []any{map[string]any{"action": "fill", "selector": "#password", "value": "hunter2"}, map[string]any{"action": "click", "selector": "#in", "submit": true}}}), false, "types a password"},
		"no approval":        {stepsConfig(map[string]any{"requireApproval": false}), false, "without asking anyone"},
		"nothing submits":    {stepsConfig(map[string]any{"steps": []any{map[string]any{"action": "click", "selector": "#save"}}}), false, "never asks for approval"},
	} {
		t.Run(name, func(t *testing.T) {
			tc.config["allowedHosts"] = []any{"erp.example.com"}
			got := Check(tc.config)
			if len(got) != 1 || got[0].Blocks != tc.blocks || !strings.Contains(got[0].Message, tc.want) {
				t.Errorf("Check = %+v", got)
			}
		})
	}
	fine := stepsConfig(map[string]any{"allowedHosts": []any{"erp.example.com"}})
	if got := Check(fine); len(got) != 0 {
		t.Errorf("a complete robot is told %+v", got)
	}
}

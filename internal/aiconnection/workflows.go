// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package aiconnection

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/gsoultan/hermod/internal/engine/registry/nodes/browser"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/llm/connect"
	"github.com/gsoultan/hermod/pkg/llm/connections"
)

// Problem is an AI step that cannot run with the vhost's settings.
type Problem struct {
	NodeID  string
	Message string
}

// stepPrefixes are the two connections a step can have: its own and its
// fallback, whose settings start with "fallback".
var stepPrefixes = []string{"", "fallback"}

// Uses names the saved connections wf's AI steps use, sorted.
func Uses(wf storage.Workflow) []string {
	var out []string
	eachStep(wf, func(_ string, config map[string]any) {
		for _, prefix := range stepPrefixes {
			if name := setting(config, prefix, "connection"); name != "" {
				out = append(out, name)
			}
		}
	})
	slices.Sort(out)
	return slices.Compact(out)
}

// CheckWorkflow reports the AI steps of wf that name a connection the vhost
// does not have, or a provider its data residency rule does not allow. An
// address that is only known once a secret is read is left to the call, which
// is checked again.
func CheckWorkflow(s connections.Settings, wf storage.Workflow) []Problem {
	var out []Problem
	eachStep(wf, func(nodeID string, config map[string]any) {
		for _, prefix := range stepPrefixes {
			if msg := checkStep(s, config, prefix); msg != "" {
				out = append(out, Problem{NodeID: nodeID, Message: msg})
			}
		}
	})
	return out
}

func checkStep(s connections.Settings, config map[string]any, prefix string) string {
	name := setting(config, prefix, "connection")
	if name == "" {
		spec := connect.Spec{
			Kind: setting(config, prefix, "provider"), BaseURL: setting(config, prefix, "baseUrl"),
			Region: setting(config, prefix, "region"), Model: setting(config, prefix, "model"),
		}
		if spec.Kind == "" || strings.Contains(spec.BaseURL, "{{") {
			return ""
		}
		if err := s.Residency.Check(spec, ""); err != nil {
			return err.Error()
		}
		return ""
	}
	c, ok := s.Find(name)
	if !ok {
		return fmt.Sprintf("this vhost has no saved AI connection named %q", name)
	}
	spec := c.Spec()
	if model := setting(config, prefix, "model"); model != "" {
		spec.Model = model
	}
	if err := s.Residency.Check(spec, c.DeclaredLocation); err != nil {
		return fmt.Sprintf("AI connection %q: %v", name, err)
	}
	return ""
}

// callsModel reports whether a step of this kind asks a model. A browser robot
// does only when it works towards a goal; in steps mode a connection left in
// its settings is never used.
func callsModel(kind string, config map[string]any) bool {
	return strings.HasPrefix(kind, "ai_") || kind == browser.NodeType && setting(config, "", "mode") == browser.ModeGoal
}

// eachStep visits the settings of every AI step of wf, and of every AI step
// an agent has as a tool.
func eachStep(wf storage.Workflow, visit func(nodeID string, config map[string]any)) {
	for _, n := range wf.Nodes {
		kind, _ := n.Config["transType"].(string)
		if kind == "" {
			kind = n.Type
		}
		if !callsModel(kind, n.Config) {
			continue
		}
		visit(n.ID, n.Config)
		for _, tool := range agentTools(n.Config["tools"]) {
			toolKind, _ := tool["kind"].(string)
			config, _ := tool["config"].(map[string]any)
			if strings.HasPrefix(toolKind, "ai_") && config != nil {
				visit(n.ID, config)
			}
		}
	}
}

// agentTools reads an agent's tools, kept as a list or as its JSON text.
func agentTools(raw any) []map[string]any {
	if text, ok := raw.(string); ok {
		var list []map[string]any
		_ = json.Unmarshal([]byte(text), &list)
		return list
	}
	items, _ := raw.([]any)
	var out []map[string]any
	for _, item := range items {
		if m, ok := item.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func setting(config map[string]any, prefix, key string) string {
	if prefix != "" {
		key = prefix + strings.ToUpper(key[:1]) + key[1:]
	}
	v, _ := config[key].(string)
	return strings.TrimSpace(v)
}

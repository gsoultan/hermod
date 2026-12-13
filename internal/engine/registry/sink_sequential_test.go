// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package registry

import (
	"testing"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/storage"
)

// The engine reads the sequential flag from the workflow node
// (internal/engine/registry/nodes/core/sink.go:19), but the only UI control
// that sets it writes to the shared sink entity's config
// (ui/src/hooks/useSinkForm.ts). Nothing copied the value across, so the
// "Sequential Control Flow" feature documented in README.md could not be
// reached from the UI at all.
//
// resolveSinkNodeSequential closes that gap. Node config wins, because
// execution semantics belong to the workflow node rather than to a connection
// that may be shared by many workflows; the entity value is only a fallback so
// existing configurations keep working.
func TestResolveSinkNodeSequential(t *testing.T) {
	tests := []struct {
		name       string
		nodeType   string
		nodeConfig map[string]any
		entity     hermod.StringMap
		want       bool
		wantSet    bool
	}{
		{
			name:       "inherits true from sink entity when node is silent",
			nodeType:   "sink",
			nodeConfig: map[string]any{},
			entity:     hermod.StringMap{"sequential": "true"},
			want:       true,
			wantSet:    true,
		},
		{
			name:       "node config wins over entity",
			nodeType:   "sink",
			nodeConfig: map[string]any{"sequential": false},
			entity:     hermod.StringMap{"sequential": "true"},
			want:       false,
			wantSet:    true,
		},
		{
			name:       "node true is preserved when entity is silent",
			nodeType:   "sink",
			nodeConfig: map[string]any{"sequential": true},
			entity:     hermod.StringMap{},
			want:       true,
			wantSet:    true,
		},
		{
			name:       "both silent leaves the flag unset",
			nodeType:   "sink",
			nodeConfig: map[string]any{},
			entity:     hermod.StringMap{},
			wantSet:    false,
		},
		{
			name:       "entity false does not set the flag",
			nodeType:   "sink",
			nodeConfig: map[string]any{},
			entity:     hermod.StringMap{"sequential": "false"},
			want:       false,
			wantSet:    true,
		},
		{
			name:       "non-sink nodes are untouched",
			nodeType:   "transformation",
			nodeConfig: map[string]any{},
			entity:     hermod.StringMap{"sequential": "true"},
			wantSet:    false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			node := &storage.WorkflowNode{Type: tc.nodeType, Config: tc.nodeConfig}

			resolveSinkNodeSequential(node, tc.entity)

			got, ok := node.Config["sequential"].(bool)
			if ok != tc.wantSet {
				t.Fatalf("sequential set = %v; want %v (config=%v)", ok, tc.wantSet, node.Config)
			}
			if tc.wantSet && got != tc.want {
				t.Errorf("sequential = %v; want %v", got, tc.want)
			}
		})
	}
}

// The sink node decides at run time whether to build an answer and whether a
// failure is its own to handle, from where its edges go. Computed once per
// start, so a message pays a map lookup, not a walk of the edges.
func TestMarkSinkChains(t *testing.T) {
	nodes := []storage.WorkflowNode{
		{ID: "end", Type: "sink", Config: map[string]any{"sequential": true}},
		{ID: "ok", Type: "sink", Config: map[string]any{"sequential": true}},
		{ID: "both", Type: "sink", Config: map[string]any{"sequential": true, "_failed_routed": true}},
		{ID: "labelled", Type: "sink", Config: map[string]any{"sequential": true}},
		{ID: "async", Type: "sink", Config: map[string]any{}},
		{ID: "t", Type: "transformation", Config: map[string]any{}},
	}
	edges := []storage.WorkflowEdge{
		{SourceID: "ok", TargetID: "t", SourceHandle: "success"},
		{SourceID: "both", TargetID: "t", SourceHandle: "success"},
		{SourceID: "both", TargetID: "t", SourceHandle: "error"},
		{SourceID: "labelled", TargetID: "t", Config: map[string]any{"label": "error"}},
		{SourceID: "async", TargetID: "t"},
	}
	markSinkChains(nodes, edges)

	for _, tc := range []struct {
		i              int
		chained, faild bool
	}{
		{0, false, false}, {1, true, false}, {2, true, true}, {3, true, true}, {4, false, false},
	} {
		c := nodes[tc.i].Config
		chained, _ := c["_chained"].(bool)
		failed, _ := c["_failed_routed"].(bool)
		if chained != tc.chained || failed != tc.faild {
			t.Errorf("%s: chained %v, failed routed %v; want %v, %v", nodes[tc.i].ID, chained, failed, tc.chained, tc.faild)
		}
	}
}

func TestResolveAnswerShape(t *testing.T) {
	for _, tc := range []struct {
		typ, named, channel, want string
		keys                      int
	}{
		{"panmail", "", "whatsapp", "sent", 3},
		{"panmail", "", "", "sent", 2},
		{"panmail", " receipt ", "push", "sent", 2},
		{"postgres", "", "", "row", 0},
		{"http", "", "", "response", 2},
		{"telegram", "", "", "sent", 3},
		{"kafka", "", "", "published", 3},
		{"mysql", "", "", "row", 2},
		{"s3", "", "", "stored", 5},
		{"salesforce", "", "", "record", 3},
		{"twitter", "", "", "sent", 1},
		{"stdout", "", "", "answer", 0},
	} {
		node := &storage.WorkflowNode{Type: "sink", Config: map[string]any{"answerField": tc.named}}
		resolveAnswerShape(node, tc.typ, hermod.StringMap{"channel": tc.channel})
		keys, _ := node.Config["_answer_keys"].([]string)
		if node.Config["_answer_field"] != tc.want || len(keys) != tc.keys {
			t.Errorf("%s/%q: field %v, keys %v; want %s and %d keys", tc.typ, tc.named, node.Config["_answer_field"], keys, tc.want, tc.keys)
		}
	}
}

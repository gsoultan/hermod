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
	"strconv"
	"strings"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/storage"
)

// resolveSinkNodeSequential makes the sequential-sink flag reachable.
//
// SinkExecutor reads node.Config["sequential"] to decide between two very
// different execution models: when false the sink node is a pass-through and
// the write happens asynchronously through the sink writers; when true the sink
// writes inline and exposes success/error branches
// (internal/engine/registry/nodes/core/sink.go).
//
// The UI, however, only ever wrote the flag onto the shared sink entity, and
// nothing carried it to the node — so the documented "Sequential Control Flow"
// feature could not be switched on from the UI.
//
// Precedence is node-first by design. Execution semantics belong to the
// workflow node: a sink entity is a reusable connection that many workflows may
// share, and letting it dictate execution order would mean editing one
// connection silently changed the behaviour of every workflow using it. The
// entity value is honoured only as a fallback so existing setups keep working
// until the control moves onto the node in the editor.
func resolveSinkNodeSequential(node *storage.WorkflowNode, entityConfig hermod.StringMap) {
	if node == nil || node.Type != "sink" {
		return
	}
	if _, ok := node.Config["sequential"].(bool); ok {
		// The node already has an explicit decision; leave it alone.
		return
	}
	raw, ok := entityConfig["sequential"]
	if !ok || raw == "" {
		return
	}
	seq, err := strconv.ParseBool(raw)
	if err != nil {
		return
	}
	if node.Config == nil {
		node.Config = map[string]any{}
	}
	node.Config["sequential"] = seq
}

// markSinkChains records, on each sink node that writes inline, whether any
// step follows it (_chained: build an answer for it) and whether its Failed
// output leads anywhere (_failed_routed: a failed write is the workflow's to
// handle, not the dead letter's). The edge's label is its configured label,
// else the handle it leaves from, as the traversal reads it.
func markSinkChains(nodes []storage.WorkflowNode, edges []storage.WorkflowEdge) {
	chained := make(map[string]bool)
	failedRouted := make(map[string]bool)
	for _, e := range edges {
		chained[e.SourceID] = true
		label := e.SourceHandle
		if l, ok := e.Config["label"].(string); ok && l != "" {
			label = l
		}
		if label == "error" {
			failedRouted[e.SourceID] = true
		}
	}
	for i := range nodes {
		node := &nodes[i]
		if node.Type != "sink" || node.Config == nil {
			continue
		}
		delete(node.Config, "_chained")
		delete(node.Config, "_failed_routed")
		if seq, _ := node.Config["sequential"].(bool); !seq {
			continue
		}
		if chained[node.ID] {
			node.Config["_chained"] = true
		}
		if failedRouted[node.ID] {
			node.Config["_failed_routed"] = true
		}
	}
}

// answerFieldByType is where each kind of sink puts its answer when the
// workflow names no field. It matches each sink's own AnswerField, and is
// needed beside it because a preview builds no sink to ask.
var answerFieldByType = map[string]string{
	"panmail": "sent", "telegram": "sent", "smtp": "sent", "fcm": "sent",
	"slack": "sent", "discord": "sent", "twitter": "sent", "facebook": "sent",
	"instagram": "sent", "linkedin": "sent", "tiktok": "sent",
	"postgres": "row", "yugabyte": "row", "pgvector": "row", "mysql": "row",
	"mariadb": "row", "mssql": "row", "oracle": "row", "sqlite": "row",
	"txsql": "row", "clickhouse": "row", "cassandra": "row", "mongodb": "row",
	"snowflake": "row", "elasticsearch": "row",
}

// panmailAnswerKeys is what a panmail send answers, by channel.
var panmailAnswerKeys = map[string][]string{
	"email":    {"message_id", "status"},
	"push":     {"message_id", "deliveries"},
	"whatsapp": {"message_id", "status", "deliveries"},
	"telegram": {"message_id", "deliveries"},
}

// resolveAnswerShape records, on a sink node, the field its kind of sink puts
// its answer under (_answer_field; a field the node names wins over it, see
// SinkExecutor) and the keys a preview fills with sample values (_answer_keys).
func resolveAnswerShape(node *storage.WorkflowNode, sinkType string, cfg hermod.StringMap) {
	if node == nil || node.Type != "sink" {
		return
	}
	if node.Config == nil {
		node.Config = map[string]any{}
	}
	field := answerFieldByType[sinkType]
	if field == "" {
		field = hermod.DefaultAnswerField
	}
	node.Config["_answer_field"] = field

	var keys []string
	switch sinkType {
	case "panmail":
		channel := strings.ToLower(cfg["channel"])
		if keys = panmailAnswerKeys[channel]; keys == nil {
			keys = panmailAnswerKeys["email"]
		}
	case "telegram":
		keys = []string{"message_id", "chat_id", "date"}
	}
	node.Config["_answer_keys"] = keys
}

// previewedByWrite are the kinds of sink whose answer a preview shows by
// writing and rolling back (hermod.PreviewingSink). A preview builds the sink
// only for these, so it opens no connection for a sink that cannot.
var previewedByWrite = map[string]bool{"postgres": true, "yugabyte": true}

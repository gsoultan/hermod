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
	"slices"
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
// needed beside it because a preview builds no sink to ask. The UI holds the
// same table (ui/src/components/workflow/Sink/sinkAnswer.ts).
var answerFieldByType = map[string]string{
	"panmail": "sent", "telegram": "sent", "smtp": "sent", "fcm": "sent",
	"slack": "sent", "discord": "sent", "twitter": "sent", "facebook": "sent",
	"instagram": "sent", "linkedin": "sent", "tiktok": "sent",
	"postgres": "row", "yugabyte": "row", "pgvector": "row", "mysql": "row",
	"mariadb": "row", "mssql": "row", "oracle": "row", "sqlite": "row",
	"txsql": "row", "clickhouse": "row", "cassandra": "row", "mongodb": "row",
	"snowflake": "row", "elasticsearch": "row", "pinecone": "row", "milvus": "row",
	"kafka": "published", "nats": "published", "pulsar": "published",
	"kinesis": "published", "pubsub": "published", "rabbitmq": "published",
	"rabbitmq_queue": "published", "mqtt": "published", "redis": "published",
	"redis_set":  "published",
	"http":       "response",
	"salesforce": "record", "servicenow": "record", "dynamics365": "record",
	"googlesheets": "record",
	"file":         "stored", "ftp": "stored", "s3": "stored", "s3-parquet": "stored",
}

// answerKeysByType is what each kind of sink answers with, beyond the common
// fields: the keys a preview fills with sample values. A kind missing here
// answers with the common fields only.
var answerKeysByType = map[string][]string{
	"telegram":       {"message_id", "chat_id", "date"},
	"slack":          {"ts", "channel"},
	"discord":        {"message_id", "channel_id"},
	"smtp":           {"recipients", "duplicate"},
	"fcm":            {"message_id", "count"},
	"twitter":        {"post_id"},
	"facebook":       {"post_id"},
	"linkedin":       {"post_id"},
	"instagram":      {"media_id"},
	"tiktok":         {"publish_id"},
	"mysql":          {"rows_affected", "last_insert_id"},
	"mariadb":        {"rows_affected", "last_insert_id"},
	"sqlite":         {"rows_affected", "last_insert_id"},
	"mssql":          {"rows_affected"},
	"oracle":         {"rows_affected"},
	"snowflake":      {"rows_affected"},
	"pgvector":       {"rows_affected"},
	"mongodb":        {"id", "matched", "modified", "upserted", "deleted"},
	"elasticsearch":  {"id", "index", "version", "result"},
	"pinecone":       {"id", "upserted"},
	"clickhouse":     {"rows_affected"},
	"cassandra":      {"applied", "statements"},
	"mqtt":           {"topic", "qos", "message_id"},
	"redis":          {"stream", "id", "duplicate"},
	"redis_set":      {"key", "written"},
	"milvus":         {"inserted", "id"},
	"kafka":          {"topic", "partition", "offset"},
	"nats":           {"stream", "sequence", "duplicate"},
	"pulsar":         {"message_id"},
	"pubsub":         {"message_id"},
	"kinesis":        {"shard_id", "sequence_number"},
	"rabbitmq_queue": {"confirmed", "routing_key"},
	"http":           {"status_code", "body"},
	"salesforce":     {"id", "created", "status_code"},
	"servicenow":     {"sys_id", "number"},
	"dynamics365":    {"id", "status_code"},
	"googlesheets":   {"updated_range", "updated_rows"},
	"file":           {"path", "size"},
	"ftp":            {"path", "size"},
	"s3":             {"bucket", "key", "etag", "size", "version_id"},
	"s3-parquet":     {"bucket", "key", "etag"},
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

	keys := answerKeysByType[sinkType]
	if sinkType == "panmail" {
		channel := strings.ToLower(cfg["channel"])
		if keys = panmailAnswerKeys[channel]; keys == nil {
			keys = panmailAnswerKeys["email"]
		}
	}
	// A copy: the node is the workflow's, the table is shared.
	node.Config["_answer_keys"] = slices.Clone(keys)
}

// previewedByWrite are the kinds of sink whose answer a preview shows by
// writing and rolling back (hermod.PreviewingSink). A preview builds the sink
// only for these, so it opens no connection for a sink that cannot.
var previewedByWrite = map[string]bool{
	"postgres": true, "yugabyte": true, "mysql": true, "mariadb": true,
	"mssql": true, "oracle": true, "sqlite": true,
}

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
	"maps"

	"github.com/gsoultan/hermod/internal/storage"
)

// snapshotWorkflow returns wf with its graph copied deeply enough that nothing
// done to wf afterwards can show through.
//
// Starting a workflow writes into its nodes: a sink's sequential flag is copied
// onto the node and transformation nodes are prepared. A plain struct copy shares
// the node slice and every node's config map, so the saved copy changed with it,
// never matched storage again, and the worker restarted the workflow on every
// sync. The saved copy is what the worker compares against, so it gets its own.
func snapshotWorkflow(wf storage.Workflow) storage.Workflow {
	out := wf
	out.Nodes = snapshotNodes(wf.Nodes)
	out.Edges = snapshotEdges(wf.Edges)
	return out
}

func snapshotNodes(nodes []storage.WorkflowNode) []storage.WorkflowNode {
	if nodes == nil {
		return nil
	}
	out := make([]storage.WorkflowNode, len(nodes))
	for i, n := range nodes {
		n.Config = snapshotConfig(n.Config)
		out[i] = n
	}
	return out
}

func snapshotEdges(edges []storage.WorkflowEdge) []storage.WorkflowEdge {
	if edges == nil {
		return nil
	}
	out := make([]storage.WorkflowEdge, len(edges))
	for i, e := range edges {
		e.Config = snapshotConfig(e.Config)
		out[i] = e
	}
	return out
}

func snapshotConfig(cfg map[string]any) map[string]any {
	if cfg == nil {
		return nil
	}
	out := make(map[string]any, len(cfg))
	for k, v := range cfg {
		out[k] = snapshotValue(v)
	}
	return out
}

// snapshotValue copies the containers a decoded JSON config can hold and returns
// anything else as it is.
func snapshotValue(v any) any {
	switch t := v.(type) {
	case map[string]any:
		return snapshotConfig(t)
	case []any:
		out := make([]any, len(t))
		for i, item := range t {
			out[i] = snapshotValue(item)
		}
		return out
	case []map[string]any:
		out := make([]map[string]any, len(t))
		for i, item := range t {
			out[i] = snapshotConfig(item)
		}
		return out
	case map[string]string:
		return maps.Clone(t)
	default:
		return v
	}
}

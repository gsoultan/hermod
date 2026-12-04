// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package advanced

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/message"
)

// aggregateIn runs one message through tr the way the engine does: the
// workflow is only in the message's metadata, stamped by the router, and the
// context carries the node ID alone.
func aggregateIn(ctx context.Context, t *testing.T, tr *AggregateTransformer, workflow string, v float64, config map[string]any) float64 {
	t.Helper()
	msg := message.AcquireMessage()
	msg.SetData("v", v)
	msg.SetMetadata("_hermod_workflow_id", workflow)
	out, err := tr.Transform(ctx, msg, config)
	if err != nil {
		t.Fatalf("Transform: %v", err)
	}
	got, ok := out.Data()["v_sum"].(float64)
	if !ok {
		t.Fatalf("v_sum = %#v, want a float64", out.Data()["v_sum"])
	}
	return got
}

// A duplicated or promoted workflow keeps its node IDs, and the engine never
// put the workflow in the transformer's context, so every copy of a workflow
// added into the same Aggregate total: two copies of a "sum of orders" node
// each reported the sum of both.
func TestAggregate_DuplicatedWorkflowsKeepTheirOwnTotals(t *testing.T) {
	tr := &AggregateTransformer{}
	ctx := context.WithValue(t.Context(), hermod.NodeIDKey, "node_1")
	config := map[string]any{"field": "v", "type": "sum"}

	aggregateIn(ctx, t, tr, "original", 10, config)
	if got := aggregateIn(ctx, t, tr, "copy", 1, config); got != 1 {
		t.Fatalf("the copy's total = %v, want 1: it counted the original's messages", got)
	}
	if got := aggregateIn(ctx, t, tr, "original", 5, config); got != 15 {
		t.Fatalf("the original's total = %v, want 15", got)
	}
}

// Before totals were kept per workflow, a persistent total was saved under a
// key with an empty workflow (":node:field:group"). After the upgrade a
// workflow must pick that total up and go on from it, not start again at zero.
func TestAggregate_SavedTotalsCarryOverToTheWorkflowKey(t *testing.T) {
	store := &memStore{data: map[string][]byte{}}
	saved, err := json.Marshal(aggState{Count: 3, Sum: 30, Min: 5, Max: 15})
	if err != nil {
		t.Fatal(err)
	}
	store.data["agg::node_1:v:"] = saved

	ctx := context.WithValue(t.Context(), hermod.NodeIDKey, "node_1")
	ctx = context.WithValue(ctx, hermod.StateStoreKey, hermod.StateStore(store))
	config := map[string]any{"field": "v", "type": "sum", "persistent": true}

	if got := aggregateIn(ctx, t, &AggregateTransformer{}, "wf1", 2, config); got != 32 {
		t.Fatalf("total after upgrade = %v, want 32 (the saved 30 plus 2)", got)
	}
	if store.data["agg:wf1:node_1:v:"] == nil {
		t.Fatal("the total was not saved under the workflow's own key")
	}
	// Copies of the workflow shared the saved total, so each copy carries it
	// over: the old entry stays for the others.
	if got := aggregateIn(ctx, t, &AggregateTransformer{}, "wf2", 1, config); got != 31 {
		t.Fatalf("a second copy's total = %v, want 31 (the saved 30 plus 1)", got)
	}
	// A restart reads the workflow's key, not the old entry again.
	if got := aggregateIn(ctx, t, &AggregateTransformer{}, "wf1", 1, config); got != 33 {
		t.Fatalf("total after a restart = %v, want 33", got)
	}
}

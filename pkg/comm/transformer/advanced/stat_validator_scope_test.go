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
	"testing"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/message"
)

// The stat validator is one instance for every workflow, and it kept its
// running mean and deviation by field name alone. Two workflows checking a
// field called "amount" shared one baseline: a workflow of small amounts made
// every record of a workflow of large ones an anomaly, and with action "drop"
// those records failed.
func TestStatValidatorBaselineIsPerWorkflowAndNode(t *testing.T) {
	tr := &StatValidatorTransformer{stats: map[string]*rollingStats{}}
	config := map[string]any{"field": "amount", "action": "drop", "min_samples": 5.0}
	send := func(workflowID string, amount float64) error {
		msg := message.AcquireMessage()
		msg.SetMetadata("_hermod_workflow_id", workflowID)
		msg.SetData("amount", amount)
		ctx := context.WithValue(t.Context(), hermod.NodeIDKey, "node_1")
		_, err := tr.Transform(ctx, msg, config)
		return err
	}
	for i := range 20 {
		if err := send("small", 10+float64(i%3)); err != nil {
			t.Fatalf("small workflow: %v", err)
		}
	}
	for i := range 20 {
		if err := send("large", 10000+float64(i%3)); err != nil {
			t.Fatalf("record %d of the large workflow was judged against the small one's baseline: %v", i, err)
		}
	}
}

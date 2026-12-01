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
	"testing"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/storage"
)

// A step's wait now carries what the plans of the queries it waited behind
// say. Those queries can be another vhost's, and findings name their tables,
// so the raw trace, served to anyone who can see this workflow, leaves them out.
func TestRawTraceLeavesOutTheHoldersPlans(t *testing.T) {
	trace := storage.MessageTrace{MessageID: "m", Steps: []hermod.TraceStep{
		{NodeID: "a"},
		{NodeID: "b", Wait: &hermod.StepWait{For: time.Second, Holders: []hermod.Holder{
			{WorkflowID: "other", Kind: "SQL step", Verdict: "slow", Findings: []hermod.PlanFinding{{Rule: "seq_scan", Table: "secret.t"}}},
		}}},
	}}
	got := withoutHolderPlans(trace)
	if h := got.Steps[1].Wait.Holders[0]; h.Verdict != "" || h.Findings != nil || h.WorkflowID != "other" {
		t.Errorf("served holder = %+v, want named without its plan", h)
	}
	if trace.Steps[1].Wait.Holders[0].Verdict != "slow" {
		t.Error("the stored trace was changed")
	}
}

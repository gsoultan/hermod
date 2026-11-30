// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package engine

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
)

// A failed step's trace carries the diagnosis its error holds, so the Runs tab
// can lay it out instead of showing the error's one long sentence.
func TestRecordTraceStep_CarriesTheErrorsDiagnosis(t *testing.T) {
	recorder := &mockTraceRecorder{}
	e := NewEngine(nil, nil, nil)
	e.traceRecorder = recorder
	e.workflowID = "wf-totals"
	e.config = DefaultConfig()
	e.config.TraceSampleRate = 1.0

	d := &hermod.Diagnosis{Kind: hermod.DiagnosisSlowQuery, Headline: "The lookup's own query was too slow"}
	err := fmt.Errorf("node n1: %w", &hermod.Diagnosed{Err: errors.New("db_lookup: slow"), Diagnosis: d})
	start := time.Now()
	e.RecordCompletedTraceStep(t.Context(), &mockMessage{id: "m"}, "n1", start, start, nil, err)

	var steps []hermod.TraceStep
	for range 50 {
		if steps = recorder.GetSteps("m"); len(steps) == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(steps) != 1 {
		t.Fatalf("recorded %d steps, want 1", len(steps))
	}
	if steps[0].Diagnosis != d || steps[0].Error != "node n1: db_lookup: slow" {
		t.Errorf("step = %+v, want the error's text and its diagnosis", steps[0])
	}
}

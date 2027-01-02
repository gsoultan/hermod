// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package sql

import (
	"reflect"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
)

// A failed step keeps its diagnosis -- what happened and what to do, laid out
// -- so the Runs tab shows it as steps with SQL to copy, not as the error's
// one long sentence. A step with no diagnosis has none.
func TestTraceStepKeepsItsDiagnosis(t *testing.T) {
	s, _ := newTraceStorage(t)
	base := time.Now().UTC().Truncate(time.Millisecond)
	d := &hermod.Diagnosis{Kind: hermod.DiagnosisSlowQuery, Headline: "The lookup's own query was too slow",
		Facts: []hermod.DiagnosisFact{{Label: "Database", Value: "Database answered in 3ms", State: hermod.FactOK}},
		Steps: []hermod.DiagnosisStep{{Kind: hermod.StepCreateIndex, Title: "Add 1 index",
			Findings: []hermod.PlanFinding{{Rule: "wrapped_column", Table: "etl.IV", Proposal: "CREATE INDEX x"}}}}}
	for i, step := range []hermod.TraceStep{
		{NodeID: "lookup", Timestamp: base, Duration: 30 * time.Second, After: map[string]any{"a": 1}, Error: "timeout", Diagnosis: d},
		{NodeID: "sink", Timestamp: base.Add(time.Millisecond), After: map[string]any{"a": 1}},
	} {
		if err := s.RecordTraceStep(t.Context(), "wf-totals", "m-1", step); err != nil {
			t.Fatalf("RecordTraceStep %d: %v", i, err)
		}
	}
	tr, err := s.GetMessageTrace(t.Context(), "wf-totals", "m-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(tr.Steps) != 2 {
		t.Fatalf("got %d steps, want 2", len(tr.Steps))
	}
	if got := tr.Steps[0].Diagnosis; !reflect.DeepEqual(got, d) {
		t.Errorf("Diagnosis = %+v, want %+v", got, d)
	}
	if tr.Steps[1].Diagnosis != nil {
		t.Errorf("a step with no diagnosis has %+v", tr.Steps[1].Diagnosis)
	}
}

// What a browser robot saw is kept with its step, and is not part of the
// message the step passes on.
func TestTraceStepKeepsItsPictures(t *testing.T) {
	s, _ := newTraceStorage(t)
	base := time.Now().UTC().Truncate(time.Millisecond)
	shots := []hermod.Picture{{Label: "1. Open the page", Image: "data:image/jpeg;base64,AAAA"}, {Label: "2. Click", Image: "data:image/jpeg;base64,BBBB"}}
	for i, step := range []hermod.TraceStep{
		{NodeID: "robot", Timestamp: base, After: map[string]any{"a": 1}, Pictures: shots},
		{NodeID: "sink", Timestamp: base.Add(time.Millisecond), After: map[string]any{"a": 1}},
	} {
		if err := s.RecordTraceStep(t.Context(), "wf-totals", "m-1", step); err != nil {
			t.Fatalf("RecordTraceStep %d: %v", i, err)
		}
	}
	tr, err := s.GetMessageTrace(t.Context(), "wf-totals", "m-1")
	if err != nil {
		t.Fatal(err)
	}
	if got := tr.Steps[0].Pictures; !reflect.DeepEqual(got, shots) {
		t.Errorf("Pictures = %+v, want %+v", got, shots)
	}
	if tr.Steps[1].Pictures != nil || !reflect.DeepEqual(tr.Steps[0].After, tr.Steps[1].Before) {
		t.Errorf("the next step has %+v", tr.Steps[1])
	}
}

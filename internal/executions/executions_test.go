// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package executions

import (
	"testing"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/comm/transformer/genai/usage"
)

// supportFlow is src -> classify -> {draft (AI) | archive}; draft -> out.
func supportFlow() storage.Workflow {
	return storage.Workflow{
		ID: "wf",
		Nodes: []storage.WorkflowNode{
			{ID: "src", Type: "source"},
			{ID: "classify", Type: "ai_classify", Config: map[string]any{"label": "Classify"}},
			{ID: "draft", Type: "transformation", Config: map[string]any{"transType": "ai_prompt"}},
			{ID: "approve", Type: "approval"},
			{ID: "out", Type: "sink"},
		},
		Edges: []storage.WorkflowEdge{
			{SourceID: "src", TargetID: "classify"},
			{SourceID: "classify", TargetID: "draft"},
			{SourceID: "draft", TargetID: "approve"},
			{SourceID: "approve", TargetID: "out"},
		},
	}
}

func usageMeta(calls, in, out int) map[string]any {
	return map[string]any{"metadata": map[string]any{
		usage.MetaCalls:        itoa(calls),
		usage.MetaInputTokens:  itoa(in),
		usage.MetaOutputTokens: itoa(out),
	}}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	s := ""
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	return s
}

func TestFromTraceComputesStatusDurationAndTokens(t *testing.T) {
	t0 := time.Date(2026, 10, 10, 9, 0, 0, 0, time.UTC)
	trace := storage.MessageTrace{
		MessageID: "run-1", WorkflowID: "wf",
		Steps: []hermod.TraceStep{
			{NodeID: "src", Timestamp: t0, After: map[string]any{"subject": "refund please"}},
			{NodeID: "classify", Timestamp: t0.Add(2 * time.Second), Duration: 2 * time.Second, After: usageMeta(1, 100, 10)},
			{NodeID: "draft", Timestamp: t0.Add(5 * time.Second), Duration: 3 * time.Second, After: usageMeta(2, 400, 210)},
			{NodeID: "approve", Timestamp: t0.Add(5100 * time.Millisecond), Duration: 100 * time.Millisecond, After: usageMeta(2, 400, 210)},
		},
	}
	ex := FromTrace(supportFlow(), trace, false)

	if ex.RunID != "run-1" || ex.Status != StatusWaiting {
		t.Fatalf("run %q status %q, want run-1 waiting (stopped at an approval)", ex.RunID, ex.Status)
	}
	if !ex.StartedAt.Equal(t0) || ex.DurationMs != 5100 {
		t.Fatalf("started %v duration %dms, want %v and 5100", ex.StartedAt, ex.DurationMs, t0)
	}
	if ex.AI != (usage.Usage{Calls: 2, InputTokens: 400, OutputTokens: 210}) {
		t.Fatalf("run AI usage = %+v", ex.AI)
	}
	if len(ex.Steps) != 4 {
		t.Fatalf("steps = %d", len(ex.Steps))
	}
	if s := ex.Steps[1]; s.NodeType != "ai_classify" || s.Label != "Classify" || s.AI.InputTokens != 100 {
		t.Fatalf("classify step = %+v", s)
	}
	if s := ex.Steps[2]; s.NodeType != "ai_prompt" || s.AI != (usage.Usage{Calls: 1, InputTokens: 300, OutputTokens: 200}) {
		t.Fatalf("draft step = %+v, want only its own call", s)
	}
	if s := ex.Steps[3]; s.AI != (usage.Usage{}) {
		t.Fatalf("approval step = %+v, want no AI usage of its own", s)
	}
	if ex.Steps[0].Output != nil {
		t.Fatal("outputs are left out unless asked for")
	}
}

func TestFromTraceFailedAndSucceeded(t *testing.T) {
	t0 := time.Now()
	failed := FromTrace(supportFlow(), storage.MessageTrace{MessageID: "r", Steps: []hermod.TraceStep{
		{NodeID: "src", Timestamp: t0},
		{NodeID: "classify", Timestamp: t0, Error: "ai_classify: 429"},
	}}, true)
	if failed.Status != StatusFailed || failed.ErrorCount != 1 || failed.Steps[1].Error == "" {
		t.Fatalf("failed run = %+v", failed)
	}

	ok := FromTrace(supportFlow(), storage.MessageTrace{MessageID: "r", Steps: []hermod.TraceStep{
		{NodeID: "src", Timestamp: t0, After: map[string]any{"a": 1}},
		{NodeID: "out", Timestamp: t0},
	}}, true)
	if ok.Status != StatusSucceeded || ok.Steps[0].Output["a"] != 1 {
		t.Fatalf("succeeded run = %+v", ok)
	}
}

// Fan-out: two branches each make a call after a shared one. Each step's
// usage is measured against what its own predecessor carried, so the shared
// call is counted once and both branch calls are counted.
func TestFromTraceTokensAcrossBranches(t *testing.T) {
	wf := storage.Workflow{
		Nodes: []storage.WorkflowNode{{ID: "src", Type: "source"}, {ID: "ai0"}, {ID: "a"}, {ID: "b"}, {ID: "x"}},
		Edges: []storage.WorkflowEdge{
			{SourceID: "src", TargetID: "ai0"}, {SourceID: "ai0", TargetID: "a"}, {SourceID: "ai0", TargetID: "x"}, {SourceID: "x", TargetID: "b"},
		},
	}
	t0 := time.Now()
	ex := FromTrace(wf, storage.MessageTrace{Steps: []hermod.TraceStep{
		{NodeID: "src", Timestamp: t0},
		{NodeID: "ai0", Timestamp: t0.Add(1), After: usageMeta(1, 10, 1)},
		{NodeID: "a", Timestamp: t0.Add(2), After: usageMeta(2, 15, 2)},
		{NodeID: "x", Timestamp: t0.Add(3), After: usageMeta(1, 10, 1)},
		{NodeID: "b", Timestamp: t0.Add(4), After: usageMeta(2, 13, 2)},
	}}, false)
	if ex.AI != (usage.Usage{Calls: 3, InputTokens: 18, OutputTokens: 3}) {
		t.Fatalf("AI = %+v, want 3 calls, 18 in, 3 out", ex.AI)
	}
}

func TestInputIsTheSourceStepWithoutEngineMetadata(t *testing.T) {
	trace := storage.MessageTrace{Steps: []hermod.TraceStep{
		{NodeID: "src", Lineage: "source_ingest", After: map[string]any{
			"subject": "hi",
			"metadata": map[string]any{
				"webhook_path": "/api/webhooks/support", usage.MetaInputTokens: "9", "_hermod_reply_id": "r-1",
			},
		}},
		{NodeID: "classify", After: map[string]any{"subject": "hi", "label": "bug"}},
	}}
	in, source, ok := Input(supportFlow(), trace)
	if !ok || source != "src" {
		t.Fatalf("input not found: ok=%v source=%q", ok, source)
	}
	if in["subject"] != "hi" || in["label"] != nil {
		t.Fatalf("input = %v, want the source step's payload", in)
	}
	md, _ := in["metadata"].(map[string]any)
	if md["webhook_path"] == nil || md[usage.MetaInputTokens] != nil || md["_hermod_reply_id"] != nil {
		t.Fatalf("metadata = %v: engine bookkeeping must not be replayed, the rest must", md)
	}
}

// A lookup that waited its turn for a connection shows that it waited, how
// long, and behind which workflow's step -- named, not by id -- and the run
// says how much of its time was waiting. It is not a failure.
func TestFromTraceShowsWhatAStepWaitedBehind(t *testing.T) {
	report := storage.Workflow{ID: "wf-report", Name: "Nightly report", Nodes: []storage.WorkflowNode{
		{ID: "n3", Type: "transformation", Config: map[string]any{"label": "Store totals"}},
	}}
	trace := storage.MessageTrace{MessageID: "m", WorkflowID: "wf", Steps: []hermod.TraceStep{
		{NodeID: "src", Timestamp: time.Unix(100, 0)},
		{NodeID: "classify", Timestamp: time.Unix(143, 0), Duration: 43 * time.Second, Wait: &hermod.StepWait{
			For: 42 * time.Second, Reason: "no free connection",
			Holders: []hermod.Holder{
				{WorkflowID: "wf-report", NodeID: "n3", Kind: "SQL step", Running: 25 * time.Second},
				{WorkflowID: "gone", Kind: "source poll", Running: time.Minute},
			},
		}},
	}}
	ex := FromTrace(supportFlow(), trace, false)
	NameHolders(&ex, func(id string) (storage.Workflow, bool) { return report, id == "wf-report" })

	if ex.Status != StatusSucceeded {
		t.Errorf("Status = %s, want succeeded: waiting is not failing", ex.Status)
	}
	if ex.WaitMs != 42000 {
		t.Errorf("WaitMs = %d, want 42000", ex.WaitMs)
	}
	w := ex.Steps[1].Wait
	if w == nil || w.ForMs != 42000 || w.Reason != "no free connection" || len(w.Holders) != 2 {
		t.Fatalf("Wait = %+v", w)
	}
	if h := w.Holders[0]; h.Workflow != "Nightly report" || h.Node != "Store totals" || h.RunningMs != 25000 || h.Kind != "SQL step" {
		t.Errorf("Holders[0] = %+v, want Nightly report / Store totals, 25s", h)
	}
	if h := w.Holders[1]; h.Workflow != "" || h.WorkflowID != "gone" {
		t.Errorf("a holder whose workflow is gone keeps its id and no name: %+v", h)
	}
	if ex.Steps[0].Wait != nil {
		t.Errorf("a step that did not wait has %+v", ex.Steps[0].Wait)
	}
}

// A step that waited behind long queries used to be told only which they
// were. What their plans say -- why each is slow, the indexes to add and the
// conditions to rewrite -- now reaches the run beside each holder. A holder in
// a workflow the caller cannot see keeps none of it: findings name its tables.
func TestFromTraceCarriesWhatTheHoldersPlansSay(t *testing.T) {
	findings := []hermod.PlanFinding{{Rule: "seq_scan", Severity: "warn", Table: "public.sales",
		Title: "Full scan", Proposal: "CREATE INDEX CONCURRENTLY ON public.sales (updated_at);"}}
	report := storage.Workflow{ID: "wf-dwh", Name: "DWH", Nodes: []storage.WorkflowNode{{ID: "n7", Type: "transformation"}}}
	trace := storage.MessageTrace{MessageID: "m", WorkflowID: "wf", Steps: []hermod.TraceStep{
		{NodeID: "classify", Timestamp: time.Unix(143, 0), Duration: 16 * time.Second, Wait: &hermod.StepWait{
			For: 15 * time.Second,
			Holders: []hermod.Holder{
				{WorkflowID: "wf-dwh", NodeID: "n7", Kind: "SQL step", Running: 35 * time.Second, Verdict: "reads every row", Findings: findings},
				{WorkflowID: "wf-other", NodeID: "n1", Kind: "SQL step", Running: 8 * time.Second, Verdict: "reads every row", Findings: findings},
			},
		}},
	}}
	ex := FromTrace(supportFlow(), trace, false)
	NameHolders(&ex, func(id string) (storage.Workflow, bool) { return report, id == "wf-dwh" })

	hs := ex.Steps[0].Wait.Holders
	if hs[0].Verdict != "reads every row" || len(hs[0].Findings) != 1 || hs[0].Findings[0].Proposal == "" {
		t.Errorf("Holders[0] = %+v, want its plan's verdict and finding", hs[0])
	}
	if hs[1].Verdict != "" || hs[1].Findings != nil {
		t.Errorf("a holder the caller cannot see shows its plan: %+v", hs[1])
	}
}

// A lookup that waited is shown what its own plan says too: it is this
// workflow's own step, so nothing is held back.
func TestFromTraceCarriesTheWaitingStepsOwnPlan(t *testing.T) {
	trace := storage.MessageTrace{MessageID: "m", WorkflowID: "wf", Steps: []hermod.TraceStep{
		{NodeID: "classify", Timestamp: time.Unix(143, 0), Wait: &hermod.StepWait{For: time.Second,
			Self: &hermod.Holder{Kind: "lookup", Findings: []hermod.PlanFinding{{Rule: "wrapped_column", Proposal: "CREATE INDEX x"}}}}},
	}}
	ex := FromTrace(supportFlow(), trace, false)
	self := ex.Steps[0].Wait.Self
	if self == nil || len(self.Findings) != 1 || self.Findings[0].Proposal != "CREATE INDEX x" {
		t.Errorf("Self = %+v, want the lookup's own finding", self)
	}
}

// A failed step's diagnosis reaches the run, so the Runs tab lays out what
// happened and what to do instead of showing the error's one long sentence.
func TestFromTraceCarriesAFailedStepsDiagnosis(t *testing.T) {
	d := &hermod.Diagnosis{Kind: hermod.DiagnosisSlowQuery, Headline: "The lookup's own query was too slow"}
	trace := storage.MessageTrace{MessageID: "m", WorkflowID: "wf", Steps: []hermod.TraceStep{
		{NodeID: "src", Timestamp: time.Unix(100, 0)},
		{NodeID: "classify", Timestamp: time.Unix(130, 0), Duration: 30 * time.Second, Error: "db_lookup: slow", Diagnosis: d},
	}}
	ex := FromTrace(supportFlow(), trace, false)
	if ex.Steps[1].Diagnosis != d || ex.Steps[0].Diagnosis != nil {
		t.Errorf("diagnoses = %+v, %+v; want only the failed step's", ex.Steps[0].Diagnosis, ex.Steps[1].Diagnosis)
	}
}

// TestFromTraceDurationIsTheRealSpanWhateverWayStepsAreStamped is the trace a
// real engine wrote for a workflow whose one node took half a second (an API
// lookup inside it). Two stamping conventions share one trace: a workflow
// node's step is stamped when it finished, but the engine's own steps
// (workflow_start, router), a sink write and a pipeline sub-step (stored
// under its transType) are stamped when they began.
//
// The run took 502ms. The Run tab used to read every timestamp as a finish
// time, so the router -- whose duration covers the whole traversal -- was
// taken to have begun 502ms before the message arrived: the run showed
// 1.00 s and started half a second early.
func TestFromTraceDurationIsTheRealSpanWhateverWayStepsAreStamped(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 10, 13, 58, 235_000_000, time.UTC)
	done := t0.Add(502 * time.Millisecond)
	wf := storage.Workflow{ID: "wf", Nodes: []storage.WorkflowNode{
		{ID: "src", Type: "source"},
		{ID: "enrich", Type: "transformation", Config: map[string]any{"transType": "api_lookup"}},
		{ID: "out", Type: "sink"},
	}}
	trace := storage.MessageTrace{MessageID: "run-1", WorkflowID: "wf", Steps: []hermod.TraceStep{
		{NodeID: "src", Timestamp: t0},
		{NodeID: "workflow_start", Timestamp: t0, Duration: 11 * time.Microsecond},
		{NodeID: "enrich", Timestamp: done, Duration: 502 * time.Millisecond},
		{NodeID: "api_lookup", Timestamp: t0, Duration: 502 * time.Millisecond},
		{NodeID: "router", Timestamp: t0, Duration: 502 * time.Millisecond},
		{NodeID: "out", Timestamp: done, Duration: 26 * time.Microsecond},
		{NodeID: "snk-out", Timestamp: done, Duration: 8 * time.Microsecond},
	}}

	ex := FromTrace(wf, trace, false)

	if !ex.StartedAt.Equal(t0) {
		t.Errorf("started %v, want %v: the run began when the message arrived", ex.StartedAt, t0)
	}
	if ex.DurationMs != 502 {
		t.Errorf("duration %dms, want 502: the run's real span", ex.DurationMs)
	}
}

// TestFromTraceEndsAtAStartStampedStepsFinish: a sink write is stamped when it
// began, so when it is the run's last step the run ends when it finished, not
// when it started.
func TestFromTraceEndsAtAStartStampedStepsFinish(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	wf := storage.Workflow{ID: "wf", Nodes: []storage.WorkflowNode{{ID: "src", Type: "source"}}}
	trace := storage.MessageTrace{MessageID: "run-1", WorkflowID: "wf", Steps: []hermod.TraceStep{
		{NodeID: "src", Timestamp: t0},
		{NodeID: "snk-out", Timestamp: t0.Add(100 * time.Millisecond), Duration: 400 * time.Millisecond},
	}}

	if ex := FromTrace(wf, trace, false); ex.DurationMs != 500 {
		t.Errorf("duration %dms, want 500: the sink write ended 500ms after the run began", ex.DurationMs)
	}
}

// A step that asks for approval part-way through its own work holds the run as
// an approval step does, until it has gone on; and its pictures are on a
// single run only.
func TestARunHeldByAStepThatAsksIsWaiting(t *testing.T) {
	t0 := time.Date(2026, 10, 10, 9, 0, 0, 0, time.UTC)
	report := func(status string) map[string]any { return map[string]any{"status": status, "entries": []any{}} }
	held := hermod.TraceStep{NodeID: "robot", Timestamp: t0, After: map[string]any{"browser_robot_run": report("awaiting_approval")},
		Pictures: []hermod.Picture{{Label: "1", Image: "data:image/jpeg;base64,AA"}}}
	row := hermod.TraceStep{NodeID: "robot", Timestamp: t0, After: map[string]any{"after": held.After}}
	gone := hermod.TraceStep{NodeID: "robot", Timestamp: t0.Add(time.Minute), After: map[string]any{"browser_robot_run": report("completed")}}
	wf := storage.Workflow{ID: "wf", Nodes: []storage.WorkflowNode{{ID: "robot", Type: "browser_robot"}}}
	for name, tc := range map[string]struct {
		steps []hermod.TraceStep
		want  string
	}{
		"held":         {[]hermod.TraceStep{held}, StatusWaiting},
		"held, a row":  {[]hermod.TraceStep{row}, StatusWaiting},
		"gone on with": {[]hermod.TraceStep{held, gone}, StatusSucceeded},
	} {
		if got := FromTrace(wf, storage.MessageTrace{Steps: tc.steps}, false); got.Status != tc.want || got.Steps[0].Pictures != nil {
			t.Errorf("%s: status = %q, want %q; pictures in a list: %v", name, got.Status, tc.want, got.Steps[0].Pictures)
		}
	}
	if got := FromTrace(wf, storage.MessageTrace{Steps: []hermod.TraceStep{held}}, true); len(got.Steps[0].Pictures) != 1 {
		t.Error("a single run has no pictures")
	}
}

// A step's cost is its own, and a run that one unpriced model answered says
// how many of its calls the total covers.
func TestFromTraceReadsTheCostOfEachStep(t *testing.T) {
	t0 := time.Date(2026, 10, 10, 9, 0, 0, 0, time.UTC)
	meta := func(calls, priced, micros, hits int) map[string]any {
		m := usageMeta(calls, 10*calls, calls)
		md := m["metadata"].(map[string]any)
		md[usage.MetaPricedCalls], md[usage.MetaCostMicros] = itoa(priced), itoa(micros)
		md[usage.MetaCurrency], md[usage.MetaCacheHits] = "EUR", itoa(hits)
		return m
	}
	ex := FromTrace(supportFlow(), storage.MessageTrace{MessageID: "r", Steps: []hermod.TraceStep{
		{NodeID: "src", Timestamp: t0},
		{NodeID: "classify", Timestamp: t0.Add(1), After: meta(1, 1, 400, 0)},
		{NodeID: "draft", Timestamp: t0.Add(2), After: meta(2, 1, 400, 1)},
	}}, false)
	if got := ex.Steps[1].AI; got.CostMicros != 400 || got.Currency != "EUR" || got.PricedCalls != 1 {
		t.Fatalf("classify = %+v", got)
	}
	if got := ex.Steps[2].AI; got.Calls != 1 || got.PricedCalls != 0 || got.CostMicros != 0 || got.CacheHits != 1 {
		t.Fatalf("draft = %+v, want one unpriced call and one cached answer", got)
	}
	if got := ex.AI; got.Calls != 2 || got.PricedCalls != 1 || got.CostMicros != 400 || got.CacheHits != 1 || got.Currency != "EUR" {
		t.Fatalf("run = %+v", got)
	}
}

// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

// Package executions reads a workflow's run history out of its message
// traces. A run is one triggering message: its trace is the run, its steps are
// the run's steps. Nothing is stored here; it is a view over the traces store,
// so retention, sampling and storage backends are the traces' own.
package executions

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/comm/transformer/genai"
)

// Run statuses.
const (
	// StatusSucceeded: no step recorded an error.
	StatusSucceeded = "succeeded"
	// StatusFailed: at least one step recorded an error.
	StatusFailed = "failed"
	// StatusWaiting: nothing failed and the run's last step is an approval, or
	// one that asked for one part-way, so the message is held until someone
	// decides.
	StatusWaiting = "waiting"
)

// Step is one node's part in a run.
type Step struct {
	NodeID     string    `json:"node_id"`
	NodeType   string    `json:"node_type,omitempty"`
	Label      string    `json:"label,omitempty"`
	Timestamp  time.Time `json:"timestamp"`
	DurationMs int64     `json:"duration_ms"`
	Error      string    `json:"error,omitempty"`
	// AI is the language model usage of this step's own calls.
	AI genai.Usage `json:"ai"`
	// Output is the message as the step left it; only on a single run.
	Output map[string]any `json:"output,omitempty"`
	// Pictures are what the step saw on a screen; only on a single run.
	Pictures []hermod.Picture `json:"pictures,omitempty"`
	// Wait is how long the step waited its turn for a connection, and
	// behind whom; nil when it did not wait. Waiting is not failing.
	Wait *Wait `json:"wait,omitempty"`
	// Diagnosis is why the step failed and what to do, laid out; nil when
	// its error carried none.
	Diagnosis *hermod.Diagnosis `json:"diagnosis,omitempty"`
}

// Wait is a step's wait for room on its database or API.
type Wait struct {
	ForMs  int64  `json:"for_ms"`
	Reason string `json:"reason,omitempty"`
	// Holders are Hermod's own queries that held the database's connections
	// when the step was refused, longest first.
	Holders []Holder `json:"holders,omitempty"`
	// Self is what the plan of the waiting step's own query says: a DB
	// Lookup's, whose query can keep it slow once it has a connection. It is
	// this workflow's own step, so it is shown as recorded.
	Self *Plan `json:"self,omitempty"`
}

// Plan is what a query's plan says: why it is slow, and the indexes to add
// and conditions to rewrite. No findings means nothing to change.
type Plan struct {
	Verdict  string               `json:"verdict,omitempty"`
	Findings []hermod.PlanFinding `json:"findings,omitempty"`
}

// Holder is one query a step waited behind: its workflow and step, by name
// once NameHolders has run, and how long it had been running. Never its text.
type Holder struct {
	WorkflowID string `json:"workflow_id,omitempty"`
	Workflow   string `json:"workflow,omitempty"`
	NodeID     string `json:"node_id,omitempty"`
	Node       string `json:"node,omitempty"`
	Kind       string `json:"kind"`
	RunningMs  int64  `json:"running_ms"`
	// Verdict and Findings are what the query's plan says: why it is slow,
	// the indexes to add and the conditions to rewrite. Only NameHolders sets
	// them, and only for a workflow the caller can see, because findings name
	// its tables.
	Verdict  string               `json:"verdict,omitempty"`
	Findings []hermod.PlanFinding `json:"findings,omitempty"`

	// plan is what the trace recorded, held back until NameHolders.
	plan hermod.Holder
}

// Execution is one run of a workflow.
type Execution struct {
	RunID      string    `json:"run_id"`
	WorkflowID string    `json:"workflow_id"`
	StartedAt  time.Time `json:"started_at"`
	DurationMs int64     `json:"duration_ms"`
	Status     string    `json:"status"`
	StepCount  int       `json:"step_count"`
	// WaitMs is how much of the run its steps spent waiting their turn.
	WaitMs     int64       `json:"wait_ms,omitempty"`
	ErrorCount int         `json:"error_count"`
	AI         genai.Usage `json:"ai"`
	Steps      []Step      `json:"steps"`
}

// FromTrace builds a run from its trace. wf supplies node types, labels and
// edges; a step whose node is no longer in wf is still listed, untyped.
// withOutput includes each step's payload, which is large; a list leaves it out.
func FromTrace(wf storage.Workflow, t storage.MessageTrace, withOutput bool) Execution {
	ex := Execution{RunID: t.MessageID, WorkflowID: t.WorkflowID, Status: StatusSucceeded}
	if ex.WorkflowID == "" {
		ex.WorkflowID = wf.ID
	}
	nodes, preds := index(wf)

	steps := slices.Clone(t.Steps)
	slices.SortStableFunc(steps, func(a, b hermod.TraceStep) int { return a.Timestamp.Compare(b.Timestamp) })

	var start, end time.Time
	cums := make([]genai.Usage, len(steps))
	for i, s := range steps {
		_, isNode := nodes[s.NodeID]
		began, ended := span(s, isNode)
		if start.IsZero() || began.Before(start) {
			start = began
		}
		if ended.After(end) {
			end = ended
		}
		cums[i] = usageIn(s.After)

		step := Step{NodeID: s.NodeID, Timestamp: s.Timestamp, DurationMs: s.Duration.Milliseconds(), Error: s.Error, Diagnosis: s.Diagnosis}
		if n, ok := nodes[s.NodeID]; ok {
			step.NodeType = nodeType(n)
			step.Label, _ = n.Config["label"].(string)
			step.AI = delta(cums[i], baseline(steps, cums, i, preds[s.NodeID], nodes))
		}
		if withOutput {
			step.Output = s.After
			step.Pictures = s.Pictures
		}
		if s.Wait != nil {
			step.Wait = waitOf(s.Wait)
			ex.WaitMs += step.Wait.ForMs
		}
		if s.Error != "" {
			ex.ErrorCount++
		}
		ex.AI = add(ex.AI, step.AI)
		ex.Steps = append(ex.Steps, step)
	}
	ex.StepCount = len(ex.Steps)
	ex.StartedAt = start
	if !start.IsZero() {
		ex.DurationMs = end.Sub(start).Milliseconds()
	}
	ex.Status = status(ex, len(steps) > 0 && asksApproval(steps[len(steps)-1]))
	return ex
}

// span is when a step began and ended. A trace holds two stamping
// conventions: a workflow node's step is stamped when the node finished
// (traversal and manual runs), while the engine's own steps (workflow_start,
// validator, router), sink writes and pipeline sub-steps, stored under their
// transType, are stamped when they began. Reading them all as finish times put
// the router -- whose duration covers the whole traversal -- one run-length
// before the message arrived, and doubled the run's duration.
func span(s hermod.TraceStep, isNode bool) (began, ended time.Time) {
	if isNode {
		return s.Timestamp.Add(-s.Duration), s.Timestamp
	}
	return s.Timestamp, s.Timestamp.Add(s.Duration)
}

func waitOf(w *hermod.StepWait) *Wait {
	out := &Wait{ForMs: w.For.Milliseconds(), Reason: w.Reason}
	if w.Self != nil {
		out.Self = &Plan{Verdict: w.Self.Verdict, Findings: slices.Clone(w.Self.Findings)}
	}
	for _, h := range w.Holders {
		out.Holders = append(out.Holders, Holder{
			WorkflowID: h.WorkflowID, NodeID: h.NodeID, Kind: h.Kind, RunningMs: h.Running.Milliseconds(), plan: h,
		})
	}
	return out
}

// NameHolders names the workflow and step of every query ex's steps waited
// behind, through lookup, with what each query's plan says. A holder whose
// workflow lookup does not find keeps its ids, and no names and no plan.
func NameHolders(ex *Execution, lookup func(workflowID string) (storage.Workflow, bool)) {
	found := map[string]*storage.Workflow{}
	find := func(id string) *storage.Workflow {
		if wf, seen := found[id]; seen {
			return wf
		}
		var wf *storage.Workflow
		if got, ok := lookup(id); ok {
			wf = &got
		}
		found[id] = wf
		return wf
	}
	for i := range ex.Steps {
		if w := ex.Steps[i].Wait; w != nil {
			for j := range w.Holders {
				w.Holders[j].name(find(w.Holders[j].WorkflowID))
			}
		}
	}
}

// name fills in the holder's workflow and step names, and what its plan says,
// from wf, when known.
func (h *Holder) name(wf *storage.Workflow) {
	if wf == nil {
		return
	}
	h.Workflow = wf.Name
	h.Verdict, h.Findings = h.plan.Verdict, slices.Clone(h.plan.Findings)
	if i := slices.IndexFunc(wf.Nodes, func(n storage.WorkflowNode) bool { return n.ID == h.NodeID }); i >= 0 {
		h.Node, _ = wf.Nodes[i].Config["label"].(string)
	}
}

// index maps a workflow's nodes by id and each node to its predecessors.
func index(wf storage.Workflow) (map[string]storage.WorkflowNode, map[string][]string) {
	nodes := make(map[string]storage.WorkflowNode, len(wf.Nodes))
	for _, n := range wf.Nodes {
		nodes[n.ID] = n
	}
	preds := make(map[string][]string)
	for _, e := range wf.Edges {
		preds[e.TargetID] = append(preds[e.TargetID], e.SourceID)
	}
	return nodes, preds
}

// asksApproval reports whether s left the message held for a person, as a step
// that asks part-way through its own work (ai_agent, browser_robot) says in
// the report it puts on the message.
func asksApproval(s hermod.TraceStep) bool {
	// A change event keeps the step's fields in its row.
	row, _ := s.After["after"].(map[string]any)
	for _, fields := range []map[string]any{s.After, row} {
		for _, v := range fields {
			if r, ok := v.(map[string]any); ok && r["status"] == "awaiting_approval" && r["entries"] != nil {
				return true
			}
		}
	}
	return false
}

func status(ex Execution, held bool) string {
	switch {
	case ex.ErrorCount > 0:
		return StatusFailed
	case len(ex.Steps) > 0 && (ex.Steps[len(ex.Steps)-1].NodeType == "approval" || held):
		return StatusWaiting
	default:
		return StatusSucceeded
	}
}

// baseline is the usage the message carried into step i: what the most recent
// earlier step of one of its predecessors carried out. Measuring against the
// node's own input, rather than whichever step happened to come before, keeps
// a fan-out's branches from counting each other's calls. When no predecessor
// step was traced (a step dropped under load), the most recent earlier step of
// a known node stands in.
func baseline(steps []hermod.TraceStep, cums []genai.Usage, i int, preds []string, nodes map[string]storage.WorkflowNode) genai.Usage {
	fallback, found := genai.Usage{}, false
	for j := i - 1; j >= 0; j-- {
		if slices.Contains(preds, steps[j].NodeID) {
			return cums[j]
		}
		if _, known := nodes[steps[j].NodeID]; known && !found {
			fallback, found = cums[j], true
		}
	}
	return fallback
}

func delta(cur, base genai.Usage) genai.Usage {
	return genai.Usage{
		Calls:        max(cur.Calls-base.Calls, 0),
		InputTokens:  max(cur.InputTokens-base.InputTokens, 0),
		OutputTokens: max(cur.OutputTokens-base.OutputTokens, 0),
	}
}

func add(a, b genai.Usage) genai.Usage {
	return genai.Usage{Calls: a.Calls + b.Calls, InputTokens: a.InputTokens + b.InputTokens, OutputTokens: a.OutputTokens + b.OutputTokens}
}

// usageIn reads the AI usage counters out of a step's stored payload. The
// metadata map is map[string]any once it has been through JSON and
// map[string]string when it has not.
func usageIn(after map[string]any) genai.Usage {
	get := func(key string) int64 {
		var v string
		switch md := after["metadata"].(type) {
		case map[string]any:
			v, _ = md[key].(string)
		case map[string]string:
			v = md[key]
		}
		n, _ := strconv.ParseInt(v, 10, 64)
		return n
	}
	return genai.Usage{Calls: get(genai.MetaAICalls), InputTokens: get(genai.MetaAIInputTokens), OutputTokens: get(genai.MetaAIOutputTokens)}
}

// nodeType is the node's type, or the transformation it runs.
func nodeType(n storage.WorkflowNode) string {
	if n.Type == "transformation" {
		if tt, _ := n.Config["transType"].(string); tt != "" {
			return tt
		}
	}
	return n.Type
}

// engineMetaPrefix marks metadata the engine writes about a message's journey
// (its reply waiter, lineage, AI counters, verdicts). None of it belongs to the
// input, and replaying it would hand a new run the old run's bookkeeping.
const engineMetaPrefix = "_hermod_"

// Input is what a run started with, for a replay: the payload of its first
// step at a source node, and that node's id. Engine bookkeeping is removed
// from the payload's metadata; everything else is kept.
func Input(wf storage.Workflow, t storage.MessageTrace) (map[string]any, string, bool) {
	sources := make(map[string]bool)
	for _, n := range wf.Nodes {
		if n.Type == "source" {
			sources[n.ID] = true
		}
	}
	steps := slices.Clone(t.Steps)
	slices.SortStableFunc(steps, func(a, b hermod.TraceStep) int { return a.Timestamp.Compare(b.Timestamp) })
	for _, s := range steps {
		if !sources[s.NodeID] || s.After == nil {
			continue
		}
		in := maps.Clone(s.After)
		switch md := in["metadata"].(type) {
		case map[string]any:
			in["metadata"] = withoutEngineMeta(md)
		case map[string]string:
			out := make(map[string]any, len(md))
			for k, v := range md {
				out[k] = v
			}
			in["metadata"] = withoutEngineMeta(out)
		}
		return in, s.NodeID, true
	}
	return nil, "", false
}

func withoutEngineMeta(md map[string]any) map[string]any {
	out := make(map[string]any, len(md))
	for k, v := range md {
		if !strings.HasPrefix(k, engineMetaPrefix) {
			out[k] = v
		}
	}
	return out
}

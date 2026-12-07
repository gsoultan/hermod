// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package vhostmove

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/gsoultan/hermod/internal/storage"
)

// Before this package, saving a workflow under another vhost changed the
// workflow row and nothing else: every source and sink it used stayed in the
// old vhost, invisible from the new one, and the editor there could not open
// them. These tests pin down what each connection does instead.

func flow(id, vhost string, nodes ...storage.WorkflowNode) storage.Workflow {
	return storage.Workflow{ID: id, Name: id, VHost: vhost, Nodes: nodes}
}

func srcNode(id, ref string) storage.WorkflowNode {
	return storage.WorkflowNode{ID: id, Type: "source", RefID: ref}
}

func sinkNode(id, ref string) storage.WorkflowNode {
	return storage.WorkflowNode{ID: id, Type: "sink", RefID: ref}
}

func lookupNode(id, sourceID string) storage.WorkflowNode {
	return storage.WorkflowNode{ID: id, Type: "transformation", Config: map[string]any{"transType": "db_lookup", "sourceId": sourceID}}
}

func itemFor(t *testing.T, p Plan, kind, id string) Item {
	t.Helper()
	for _, it := range p.Items {
		if it.Kind == kind && it.ID == id {
			return it
		}
	}
	t.Fatalf("plan has no %s %s: %+v", kind, id, p.Items)
	return Item{}
}

func TestPlanDecidesEachConnection(t *testing.T) {
	st := newFakeStore()
	st.addSource(storage.Source{ID: "api", Name: "Students API", Type: "http", VHost: "academic", Config: map[string]string{"url": "https://students"}})
	st.addSource(storage.Source{ID: "cdc", Name: "Academic Postgres", Type: "postgres", VHost: "academic", Config: map[string]string{"host": "pg", "use_cdc": "true"}})
	st.addSink(storage.Sink{ID: "mysql", Name: "Registrar MySQL", Type: "mysql", VHost: "academic", Config: map[string]string{"host": "{{secret.REG_HOST}}"}})
	st.addSink(storage.Sink{ID: "reg-db", Name: "Registrar DB", Type: "mysql", VHost: "register", Config: map[string]string{"host": "reg.internal"}})
	st.addSink(storage.Sink{ID: "kafka", Name: "Audit Kafka", Type: "kafka", VHost: "academic", Config: map[string]string{"brokers": "k:9092"}})
	st.addSink(storage.Sink{ID: "shared", Name: "Everyone's log", Type: "http", VHost: "default", Config: map[string]string{"url": "https://log"}})

	moving := flow("enroll", "register",
		srcNode("n1", "cdc"), srcNode("n2", "api"), lookupNode("n3", "cdc"),
		sinkNode("n4", "mysql"), sinkNode("n5", "kafka"), sinkNode("n6", "shared"))
	st.addWorkflow(flow("enroll", "academic", moving.Nodes...))
	st.addWorkflow(flow("grades", "academic", srcNode("g1", "cdc")))
	st.addWorkflow(flow("catalog", "academic", sinkNode("c1", "kafka")))

	secrets := fakeSecrets{values: map[string]map[string]string{"academic": {"REG_HOST": "reg.internal"}}}
	p, err := Planner{Store: st, Secrets: secrets}.Plan(t.Context(), moving, "academic")
	if err != nil {
		t.Fatal(err)
	}

	if got := itemFor(t, p, KindSink, "mysql"); got.Action != UseExisting || got.Target == nil || got.Target.ID != "reg-db" || !got.DeleteOld {
		t.Errorf("same connection already in register: %+v", got)
	}
	if got := itemFor(t, p, KindSink, "kafka"); got.Action != Copy || len(got.UsedBy) != 1 || got.UsedBy[0].ID != "catalog" {
		t.Errorf("used by a flow staying behind: %+v", got)
	}
	if got := itemFor(t, p, KindSource, "api"); got.Action != Move {
		t.Errorf("used by nothing else: %+v", got)
	}
	if got := itemFor(t, p, KindSource, "cdc"); got.Action != Keep || got.Reason != ReasonPositionBound {
		t.Errorf("shared CDC source: %+v", got)
	}
	if got := itemFor(t, p, KindSource, "cdc"); strings.Join(got.NodeIDs, ",") != "n1,n3" {
		t.Errorf("the CDC source is named by the source step and the lookup: %v", got.NodeIDs)
	}
	for _, it := range p.Items {
		if it.ID == "shared" {
			t.Errorf("a connection in a third vhost is not the move's business: %+v", it)
		}
	}
	if len(p.Problems) != 0 {
		t.Errorf("problems: %+v", p.Problems)
	}
}

func TestPlanMovesAnUnsharedCDCSource(t *testing.T) {
	st := newFakeStore()
	st.addSource(storage.Source{ID: "cdc", Name: "pg", Type: "postgres", VHost: "a", Config: map[string]string{"host": "pg"}, State: map[string]string{"lsn": "0/1"}})
	st.addSource(storage.Source{ID: "twin", Name: "pg b", Type: "postgres", VHost: "b", Config: map[string]string{"host": "pg"}})
	wf := flow("w", "b", srcNode("n1", "cdc"))
	st.addWorkflow(flow("w", "a", wf.Nodes...))

	p, err := Planner{Store: st}.Plan(t.Context(), wf, "a")
	if err != nil {
		t.Fatal(err)
	}
	// Not "use b's twin": that would switch the flow to another position.
	if got := itemFor(t, p, KindSource, "cdc"); got.Action != Move {
		t.Errorf("unshared CDC source: %+v", got)
	}
}

func TestPlanSameConnectionComparesResolvedSecrets(t *testing.T) {
	for _, tc := range []struct {
		name    string
		bHost   string
		want    Action
		secrets fakeSecrets
	}{
		{"the same text names a different server in each vhost", "{{secret.HOST}}", Move,
			fakeSecrets{values: map[string]map[string]string{"a": {"HOST": "one"}, "b": {"HOST": "two"}}}},
		{"different text, same server once resolved", "{{secret.HOST}}", UseExisting,
			fakeSecrets{values: map[string]map[string]string{"a": {"HOST": "one"}, "b": {"HOST": "one"}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := newFakeStore()
			st.addSink(storage.Sink{ID: "s", Name: "s", Type: "http", VHost: "a", Config: map[string]string{"url": "{{secret.HOST}}"}})
			st.addSink(storage.Sink{ID: "t", Name: "t", Type: "http", VHost: "b", Config: map[string]string{"url": tc.bHost}})
			wf := flow("w", "b", sinkNode("n", "s"))
			st.addWorkflow(flow("w", "a", wf.Nodes...))
			p, err := Planner{Store: st, Secrets: tc.secrets}.Plan(t.Context(), wf, "a")
			if err != nil {
				t.Fatal(err)
			}
			if got := itemFor(t, p, KindSink, "s"); got.Action != tc.want {
				t.Errorf("action = %s, want %s", got.Action, tc.want)
			}
		})
	}
}

func TestPlanWithoutSecretsNeverCallsReferencesTheSame(t *testing.T) {
	st := newFakeStore()
	st.addSink(storage.Sink{ID: "s", Name: "s", Type: "http", VHost: "a", Config: map[string]string{"url": "{{secret.HOST}}"}})
	st.addSink(storage.Sink{ID: "t", Name: "t", Type: "http", VHost: "b", Config: map[string]string{"url": "{{secret.HOST}}"}})
	wf := flow("w", "b", sinkNode("n", "s"))
	st.addWorkflow(flow("w", "a", wf.Nodes...))
	p, err := Planner{Store: st}.Plan(t.Context(), wf, "a")
	if err != nil {
		t.Fatal(err)
	}
	if got := itemFor(t, p, KindSink, "s"); got.Action != Move {
		t.Errorf("unresolvable references were treated as equal: %+v", got)
	}
}

func TestPlanKeepsLinkedConnectionsTogether(t *testing.T) {
	st := newFakeStore()
	st.addSink(storage.Sink{ID: "grp", Name: "group", Type: "txgroup", VHost: "a", Config: map[string]string{"members": "m1, m2"}})
	st.addSink(storage.Sink{ID: "m1", Name: "m1", Type: "postgres", VHost: "a", Config: map[string]string{"host": "x"}})
	st.addSink(storage.Sink{ID: "m2", Name: "m2", Type: "postgres", VHost: "a", Config: map[string]string{"host": "y"}})
	st.addSource(storage.Source{ID: "batch", Name: "batch", Type: "batch_sql", VHost: "a", Config: map[string]string{"source_id": "db"}})
	st.addSource(storage.Source{ID: "db", Name: "db", Type: "mysql", VHost: "a", Config: map[string]string{"host": "z", "use_cdc": "false"}})

	wf := flow("w", "b", srcNode("n1", "batch"), sinkNode("n2", "grp"))
	st.addWorkflow(flow("w", "a", wf.Nodes...))
	// m2 is also written by another flow, so the group cannot leave without it.
	st.addWorkflow(flow("other", "a", sinkNode("o1", "m2")))

	p, err := Planner{Store: st}.Plan(t.Context(), wf, "a")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"grp", "m1", "m2"} {
		if got := itemFor(t, p, KindSink, id); got.Action != Keep || got.Reason != ReasonLinked {
			t.Errorf("sink %s: %+v", id, got)
		}
	}
	for _, id := range []string{"batch", "db"} {
		if got := itemFor(t, p, KindSource, id); got.Action != Move {
			t.Errorf("source %s moves with the batch source that uses it: %+v", id, got)
		}
	}
}

func TestPlanCountsAnotherFlowsBatchSourceAsAUse(t *testing.T) {
	st := newFakeStore()
	st.addSource(storage.Source{ID: "db", Name: "db", Type: "mysql", VHost: "a", Config: map[string]string{"host": "z", "use_cdc": "false"}})
	st.addSource(storage.Source{ID: "batch", Name: "batch", Type: "batch_sql", VHost: "a", Config: map[string]string{"source_id": "db"}})
	wf := flow("w", "b", lookupNode("n1", "db"), sinkNode("n2", "x"))
	st.addWorkflow(flow("w", "a", wf.Nodes...))
	st.addWorkflow(flow("other", "a", srcNode("o1", "batch")))

	p, err := Planner{Store: st}.Plan(t.Context(), wf, "a")
	if err != nil {
		t.Fatal(err)
	}
	if got := itemFor(t, p, KindSource, "db"); got.Action != Copy {
		t.Errorf("db is used by another flow through its batch source: %+v", got)
	}
}

func TestPlanReportsMissingSecrets(t *testing.T) {
	st := newFakeStore()
	st.addSink(storage.Sink{ID: "s", Name: "Hook", Type: "http", VHost: "a", Config: map[string]string{"url": "{{secret.HOOK}}"}})
	wf := flow("w", "b", sinkNode("n", "s"), storage.WorkflowNode{ID: "mask", Type: "transformation"})
	st.addWorkflow(flow("w", "a", wf.Nodes...))
	secrets := fakeSecrets{
		values:    map[string]map[string]string{"a": {"HOOK": "https://x"}},
		stepError: errors.New(`step mask reads [secret EMAIL_SALT], which vhost "b" does not have`),
		stepVHost: new(string),
	}
	p, err := Planner{Store: st, Secrets: secrets}.Plan(t.Context(), wf, "a")
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, pr := range p.Problems {
		kinds = append(kinds, pr.Kind)
	}
	if strings.Join(kinds, ",") != ProblemConnectionSecret+","+ProblemStepSecret {
		t.Fatalf("problems = %+v", p.Problems)
	}
	if !strings.Contains(p.Problems[0].Message, "Hook") || !strings.Contains(p.Problems[0].Message, `"b"`) {
		t.Errorf("connection problem does not name the connection and vhost: %q", p.Problems[0].Message)
	}
	if got := *secrets.stepVHost; got != "b" {
		t.Errorf("steps were checked in vhost %q, want the new one", got)
	}
}

func TestPlanListsSubflowCalls(t *testing.T) {
	st := newFakeStore()
	st.addWorkflow(storage.Workflow{ID: "norm", Name: "Normalise address", VHost: "a"})
	wf := flow("w", "b", storage.WorkflowNode{ID: "call", Type: "subflow", Config: map[string]any{"subflow_id": "norm"}})
	st.addWorkflow(flow("w", "a", wf.Nodes...))
	p, err := Planner{Store: st}.Plan(t.Context(), wf, "a")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Subflows) != 1 || p.Subflows[0].NodeID != "call" || p.Subflows[0].Name != "Normalise address" || p.Subflows[0].VHost != "a" {
		t.Errorf("subflows = %+v", p.Subflows)
	}
}

func TestPlanNothingToDoWhenTheVHostIsUnchanged(t *testing.T) {
	st := newFakeStore()
	st.addSource(storage.Source{ID: "s", Name: "s", Type: "http", VHost: "default"})
	wf := flow("w", "", srcNode("n", "s"))
	p, err := Planner{Store: st}.Plan(t.Context(), wf, "default")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Items) != 0 || p.Moving() {
		t.Errorf("empty and default are the same vhost: %+v", p)
	}
}

func TestPlanToleratesBrokenReferences(t *testing.T) {
	st := newFakeStore()
	// A node naming a connection that no longer exists, an empty ref, a nil
	// config, a non-string sourceId and a composite pointing at itself.
	st.addSink(storage.Sink{ID: "loop", Name: "loop", Type: "failover", VHost: "a", Config: map[string]string{"primary_id": "loop", "fallback_ids": "gone,,loop"}})
	wf := flow("w", "b",
		srcNode("n1", "missing"), srcNode("n2", ""), sinkNode("n3", "loop"),
		storage.WorkflowNode{ID: "n4", Type: "transformation", Config: map[string]any{"sourceId": 42}},
		storage.WorkflowNode{ID: "n5", Type: "transformation"})
	st.addWorkflow(flow("w", "a", wf.Nodes...))
	p, err := Planner{Store: st}.Plan(context.Background(), wf, "a")
	if err != nil {
		t.Fatal(err)
	}
	if got := itemFor(t, p, KindSink, "loop"); got.Action != Move {
		t.Errorf("loop: %+v", got)
	}
	if len(p.Items) != 1 {
		t.Errorf("items = %+v", p.Items)
	}
}

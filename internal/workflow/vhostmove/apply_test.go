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
	"errors"
	"fmt"
	"testing"

	"github.com/gsoultan/hermod/internal/storage"
)

func ids() func() string {
	n := 0
	return func() string { n++; return fmt.Sprintf("new-%d", n) }
}

// moveFixture is the enrolments flow leaving "academic" for "register".
func moveFixture() (*fakeStore, storage.Workflow) {
	st := newFakeStore()
	st.addSource(storage.Source{ID: "api", Name: "Students API", Type: "http", VHost: "academic", Config: map[string]string{"url": "https://students"}})
	st.addSource(storage.Source{ID: "lk", Name: "Lookup DB", Type: "mysql", VHost: "academic", Config: map[string]string{"host": "lk", "use_cdc": "false"}, Sample: `{"a":1}`, State: map[string]string{}})
	st.addSink(storage.Sink{ID: "mysql", Name: "Registrar MySQL", Type: "mysql", VHost: "academic", Config: map[string]string{"host": "reg"}})
	st.addSink(storage.Sink{ID: "reg-db", Name: "Registrar DB", Type: "mysql", VHost: "register", Config: map[string]string{"host": "reg"}})
	st.addSink(storage.Sink{ID: "kafka", Name: "Audit Kafka", Type: "kafka", VHost: "academic", Config: map[string]string{"brokers": "k"}})
	// A sink in register already holds the copy's natural name.
	st.addSink(storage.Sink{ID: "taken", Name: "Audit Kafka (register)", Type: "http", VHost: "register"})

	lookupCfg := map[string]any{"transType": "db_lookup", "sourceId": "lk"}
	wf := flow("enroll", "register", srcNode("n1", "api"),
		storage.WorkflowNode{ID: "n2", Type: "transformation", Config: lookupCfg},
		sinkNode("n3", "mysql"), sinkNode("n4", "kafka"))
	st.addWorkflow(flow("enroll", "academic", wf.Nodes...))
	st.addWorkflow(flow("catalog", "academic", sinkNode("c1", "kafka"), lookupNode("c2", "lk")))
	return st, wf
}

func TestApplyCarriesOutThePlan(t *testing.T) {
	st, wf := moveFixture()
	p, err := Planner{Store: st}.Plan(t.Context(), wf, "academic")
	if err != nil {
		t.Fatal(err)
	}
	m := Mover{Store: st, Updater: st, NewID: ids()}
	moved, done, err := m.Apply(t.Context(), p, wf)
	if err != nil {
		t.Fatal(err)
	}

	if got := st.sources["api"].VHost; got != "register" {
		t.Errorf("unshared source stayed in %q", got)
	}
	copyID := moved.Nodes[3].RefID
	if copyID == "kafka" || st.sinks[copyID].VHost != "register" || st.sinks[copyID].Name != "Audit Kafka (register) 2" {
		t.Errorf("kafka copy: id %q record %+v", copyID, st.sinks[copyID])
	}
	if st.sinks["kafka"].VHost != "academic" {
		t.Error("the original kafka sink left the flow that still uses it")
	}
	lkCopy, _ := moved.Nodes[1].Config["sourceId"].(string)
	if c := st.sources[lkCopy]; c.VHost != "register" || c.State != nil || c.Sample != `{"a":1}` {
		t.Errorf("lookup source copy %q: %+v", lkCopy, c)
	}
	if moved.Nodes[2].RefID != "reg-db" {
		t.Errorf("sink step points at %q, want register's own", moved.Nodes[2].RefID)
	}
	// The caller's nodes are untouched: the request body is not ours to edit.
	if wf.Nodes[1].Config["sourceId"] != "lk" || wf.Nodes[2].RefID != "mysql" {
		t.Errorf("Apply changed the workflow it was given: %+v", wf.Nodes)
	}

	// The save happens here, then Finish deletes what is no longer used.
	st.addWorkflow(moved)
	report := m.Finish(t.Context(), done, moved.ID)
	if _, ok := st.sinks["mysql"]; ok {
		t.Error("the old sink replaced by register's own was not deleted")
	}
	got := map[string]Item{}
	for _, it := range report.Items {
		got[it.ID] = it
	}
	if !got["mysql"].Deleted || got["kafka"].NewName != "Audit Kafka (register) 2" || got["api"].NewID != "" {
		t.Errorf("report = %+v", report.Items)
	}
}

func TestFinishKeepsAnOldConnectionSomeoneStartedUsing(t *testing.T) {
	st, wf := moveFixture()
	p, _ := Planner{Store: st}.Plan(t.Context(), wf, "academic")
	m := Mover{Store: st, Updater: st, NewID: ids()}
	moved, done, err := m.Apply(t.Context(), p, wf)
	if err != nil {
		t.Fatal(err)
	}
	st.addWorkflow(moved)
	// Between the plan and the save, another flow picked up the old sink.
	st.addWorkflow(flow("late", "academic", sinkNode("l1", "mysql")))
	report := m.Finish(t.Context(), done, moved.ID)
	if _, ok := st.sinks["mysql"]; !ok {
		t.Fatal("deleted a sink another flow uses")
	}
	for _, it := range report.Items {
		if it.ID == "mysql" && (it.Deleted || it.Note == "") {
			t.Errorf("report does not say why it was kept: %+v", it)
		}
	}
}

func TestFinishReportsAFailedDeleteWithoutFailing(t *testing.T) {
	st, wf := moveFixture()
	p, _ := Planner{Store: st}.Plan(t.Context(), wf, "academic")
	m := Mover{Store: st, Updater: st, NewID: ids()}
	moved, done, _ := m.Apply(t.Context(), p, wf)
	st.addWorkflow(moved)
	st.failOn["DeleteSink"] = errors.New("disk full")
	report := m.Finish(t.Context(), done, moved.ID)
	for _, it := range report.Items {
		if it.ID == "mysql" && (it.Deleted || it.Note == "") {
			t.Errorf("a failed delete is not reported: %+v", it)
		}
	}
}

// A failure part-way must leave things as they were: nothing copied, nothing
// moved, so the workflow, still saved in the old vhost, still finds them.
func TestApplyUndoesWhatItDidWhenAStepFails(t *testing.T) {
	for _, op := range []string{"CreateSink", "CreateSource", "UpdateSource"} {
		t.Run(op, func(t *testing.T) {
			st, wf := moveFixture()
			before := len(st.sources) + len(st.sinks)
			p, _ := Planner{Store: st}.Plan(t.Context(), wf, "academic")
			st.failOn[op] = errors.New("boom")
			_, _, err := Mover{Store: st, Updater: st, NewID: ids()}.Apply(t.Context(), p, wf)
			if err == nil {
				t.Fatal("Apply succeeded although a write failed")
			}
			if got := len(st.sources) + len(st.sinks); got != before {
				t.Errorf("%d connections left behind after the undo, want %d", got, before)
			}
			if st.sources["api"].VHost != "academic" {
				t.Error("a moved source was not moved back")
			}
		})
	}
}

func TestUndoPutsEverythingBackAfterAFailedSave(t *testing.T) {
	st, wf := moveFixture()
	before := len(st.sources) + len(st.sinks)
	p, _ := Planner{Store: st}.Plan(t.Context(), wf, "academic")
	m := Mover{Store: st, Updater: st, NewID: ids()}
	_, done, err := m.Apply(t.Context(), p, wf)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Undo(t.Context(), done); err != nil {
		t.Fatal(err)
	}
	if got := len(st.sources) + len(st.sinks); got != before || st.sources["api"].VHost != "academic" {
		t.Errorf("after undo: %d connections, api in %q", got, st.sources["api"].VHost)
	}
}

func TestApplyRefusesAPlanWithProblems(t *testing.T) {
	st, wf := moveFixture()
	p := Plan{From: "academic", To: "register", Problems: []Problem{{Kind: ProblemStepSecret, Message: "step x reads secret Y"}}}
	if _, _, err := (Mover{Store: st, Updater: st, NewID: ids()}).Apply(t.Context(), p, wf); err == nil {
		t.Fatal("applied a plan with problems")
	}
}

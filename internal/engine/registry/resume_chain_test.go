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
	"context"
	"sync"
	"testing"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/comm/message"
	pkgengine "github.com/gsoultan/hermod/pkg/engine"
)

// keepingSink keeps a copy of every record it is given.
type keepingSink struct {
	mu   sync.Mutex
	rows []map[string]any
}

func (k *keepingSink) Write(_ context.Context, msg hermod.Message) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.rows = append(k.rows, msg.Clone().Data())
	return nil
}
func (k *keepingSink) Ping(context.Context) error { return nil }
func (k *keepingSink) Close() error               { return nil }

func (k *keepingSink) got() []map[string]any {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.rows
}

// resumeChain is W -> K (continuing) -> A on Written, B on Failed.
func resumeChain() (storage.Workflow, map[string]*storage.WorkflowNode, map[string][]string, map[string]int) {
	wf := storage.Workflow{
		ID: "wf-resume-chain",
		Nodes: []storage.WorkflowNode{
			{ID: "W", Type: "wait"},
			{ID: "K", Type: "sink", Config: map[string]any{"sequential": true, "answerField": "sent"}},
			{ID: "A", Type: "sink"},
			{ID: "B", Type: "sink"},
		},
		Edges: []storage.WorkflowEdge{
			{SourceID: "W", TargetID: "K"},
			{SourceID: "K", TargetID: "A", SourceHandle: "success"},
			{SourceID: "K", TargetID: "B", SourceHandle: "error"},
		},
	}
	markSinkChains(wf.Nodes, wf.Edges)
	nodeMap, adj := workflowGraph(wf)
	return wf, nodeMap, adj, map[string]int{"K": 0, "A": 1, "B": 2}
}

func resumeInto(t *testing.T, k hermod.Sink) (a, b *keepingSink, dlq *parkingSink) {
	t.Helper()
	wf, nodeMap, adj, idx := resumeChain()
	a, b, dlq = &keepingSink{}, &keepingSink{}, &parkingSink{}
	eng := pkgengine.NewEngine(nil, nil, nil)
	eng.SetDeadLetterSink(dlq)
	m := message.AcquireMessage()
	defer m.Release()
	m.SetID("resumed-1")
	m.SetData("order", "A-1")
	(&Registry{}).resumeFromNode(t.Context(), wf.ID, "W", m, eng, wf, nodeMap, adj,
		[]hermod.Sink{k, a, b}, idx, "")
	return a, b, dlq
}

// A resumed record (after a wait or an approval, a dead-letter replay, Run
// now) reached a continuing sink, which wrote it inline, then the replay wrote
// it again and stopped: two sends, and nothing after the sink ever ran.
func TestAResumedRecordWritesAContinuingSinkOnceAndGoesOn(t *testing.T) {
	k := &keepingSink{}
	a, b, _ := resumeInto(t, k)

	if n := len(k.got()); n != 1 {
		t.Errorf("the continuing sink was written %d time(s), want 1", n)
	}
	rows := a.got()
	if len(rows) != 1 {
		t.Fatalf("the Written output got %d record(s), want 1", len(rows))
	}
	if sent, _ := rows[0]["sent"].(map[string]any); sent["attempts"] == nil {
		t.Errorf("record %v; want the answer under sent", rows[0])
	}
	if len(b.got()) != 0 {
		t.Errorf("the Failed output ran for a write that landed")
	}
}

func TestAResumedRecordTakesTheFailedOutput(t *testing.T) {
	a, b, dlq := resumeInto(t, refusingSink{})

	rows := b.got()
	if len(rows) != 1 {
		t.Fatalf("the Failed output got %d record(s), want 1", len(rows))
	}
	if sent, _ := rows[0]["sent"].(map[string]any); sent["error_code"] != "failed" {
		t.Errorf("record %v; want the failure under sent", rows[0])
	}
	if len(a.got()) != 0 || dlq.count() != 0 {
		t.Errorf("written %d, dead-lettered %d; the Failed output handled it", len(a.got()), dlq.count())
	}
}

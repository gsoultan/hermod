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
	"testing"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/comm/message"
	"github.com/gsoultan/hermod/pkg/comm/transformer"
)

// panicsOnEveryMessage is a transformation with a bug in it.
type panicsOnEveryMessage struct{}

func (panicsOnEveryMessage) Transform(context.Context, hermod.Message, map[string]any) (hermod.Message, error) {
	var m map[string]any
	m["boom"] = true // nil map write: the kind of bug a node can ship with
	return nil, nil
}

// droppedRecordSource emits one record that the filter branch drops.
type droppedRecordSource struct {
	twoRecordSource
}

func (s *droppedRecordSource) Read(ctx context.Context) (hermod.Message, error) {
	s.mu.Lock()
	n := s.sent
	if n < 1 {
		s.sent++
	}
	s.mu.Unlock()
	if n >= 1 {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	msg := message.AcquireMessage()
	msg.SetID("lost-to-a-panic")
	msg.SetData("keep", "no")
	return msg, nil
}

// A node that panics has not handled the record, so the record must not be
// acknowledged as though a filter had dropped it.
//
// The traversal recovered the panic and logged it, but recorded nothing on the
// walk. With a sibling branch whose filter dropped the record, the walk then
// read as "filtered on purpose", the engine acknowledged it, and the source —
// a CDC slot, say — moved past a change that no sink ever received. Nothing
// counted it as failed.
func TestARecordANodePanicsOnIsNotAcknowledgedAsFiltered(t *testing.T) {
	transformer.Register("test_panics_on_every_message", panicsOnEveryMessage{})

	reg := NewRegistry(newPipeStorage())
	sinks := map[string]*pipeSink{"snk-out": {name: "out"}}
	src := &droppedRecordSource{}

	wf := storage.Workflow{
		ID:   "wf-node-panic",
		Name: "wf-node-panic",
		Nodes: []storage.WorkflowNode{
			{ID: "src", Type: "source", RefID: "s-records"},
			{ID: "only-kept", Type: "transformation", Config: map[string]any{
				"transType": "filter_data", "field": "keep", "operator": "=", "value": "yes",
			}},
			{ID: "buggy", Type: "transformation", Config: map[string]any{"transType": "test_panics_on_every_message"}},
			{ID: "out", Type: "sink", RefID: "snk-out"},
		},
		Edges: []storage.WorkflowEdge{
			{ID: "e1", SourceID: "src", TargetID: "only-kept"},
			{ID: "e2", SourceID: "only-kept", TargetID: "out"},
			{ID: "e3", SourceID: "src", TargetID: "buggy"},
			{ID: "e4", SourceID: "buggy", TargetID: "out"},
		},
		MaxRetries:    1,
		RetryInterval: "10ms",
	}
	stop := startForeachPipeline(t, reg, wf, src, sinks)
	defer stop()

	if waitUntil(t, 3*time.Second, "the record a node panicked on to be acknowledged", func() bool {
		return src.wasAcked("lost-to-a-panic")
	}) {
		t.Error("a record a node panicked on was acknowledged as filtered; its source moved past a change no sink received")
	}
}

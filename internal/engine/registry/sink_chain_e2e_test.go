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
	"github.com/gsoultan/hermod/internal/factory"
	"github.com/gsoultan/hermod/internal/storage"
)

// replySink is a pipeSink whose destination answers with a message id.
type replySink struct{ *pipeSink }

func (s replySink) WriteAnswer(ctx context.Context, msg hermod.Message) (map[string]any, error) {
	if err := s.Write(ctx, msg); err != nil {
		return nil, err
	}
	return map[string]any{"message_id": "id-" + msg.ID(), "status": "accepted"}, nil
}

func (replySink) AnswerField() string { return "sent" }

// chainWorkflow is src -> send (continuing) -> written / failed.
func sendChainWorkflow(id string) storage.Workflow {
	return storage.Workflow{
		ID:   id,
		Name: id,
		Nodes: []storage.WorkflowNode{
			{ID: "src", Type: "source", RefID: "s-orders"},
			{ID: "send", Type: "sink", RefID: "snk-send", Config: map[string]any{"sequential": true, "label": "WhatsApp"}},
			{ID: "written", Type: "sink", RefID: "snk-written"},
			{ID: "failed", Type: "sink", RefID: "snk-failed"},
		},
		Edges: []storage.WorkflowEdge{
			{ID: "e1", SourceID: "src", TargetID: "send"},
			{ID: "e2", SourceID: "send", TargetID: "written", SourceHandle: "success"},
			{ID: "e3", SourceID: "send", TargetID: "failed", SourceHandle: "error"},
		},
		MaxRetries:    4,
		RetryInterval: "5ms",
	}
}

func startChain(t *testing.T, wf storage.Workflow, send hermod.Sink, sinks map[string]*pipeSink) {
	t.Helper()
	reg := NewRegistry(newPipeStorage())
	reg.SetFactories(
		func(factory.SourceConfig) (hermod.Source, error) { return &arraySource{count: 3}, nil },
		func(cfg factory.SinkConfig) (hermod.Sink, error) {
			if cfg.ID == "snk-send" {
				return send, nil
			}
			return sinks[cfg.ID], nil
		},
	)
	if err := reg.StartWorkflow(wf.ID, wf); err != nil {
		t.Fatalf("StartWorkflow: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = reg.StopEngine(ctx, wf.ID)
	})
}

// The steps after a continuing sink read what the destination answered.
func TestAChainedSinkHandsItsAnswerToTheNextStep(t *testing.T) {
	sinks := map[string]*pipeSink{"snk-written": {name: "written"}, "snk-failed": {name: "failed"}}
	startChain(t, sendChainWorkflow("wf-chain-answer"), replySink{&pipeSink{name: "send"}}, sinks)

	if !waitUntil(t, 20*time.Second, "three records after the send", func() bool { return sinks["snk-written"].count() >= 3 }) {
		t.Fatalf("written got %d", sinks["snk-written"].count())
	}
	for _, row := range sinks["snk-written"].received() {
		sent, _ := row["sent"].(map[string]any)
		if sent["status"] != "accepted" || sent["message_id"] == nil || sent["attempts"] == nil || sent["written_at"] == nil {
			t.Errorf("sent = %v; want the answer with the common fields", sent)
		}
	}
	if n := sinks["snk-failed"].count(); n != 0 {
		t.Errorf("the Failed output got %d record(s) from writes that landed", n)
	}
}

// An inline write was tried once, so one dropped connection sent the record
// to the Failed output (or the dead letter) although the sink's retries would
// have delivered it.
func TestAChainedSinkRetriesBeforeFailing(t *testing.T) {
	sinks := map[string]*pipeSink{"snk-written": {name: "written"}, "snk-failed": {name: "failed"}}
	send := &pipeSink{name: "send", failUntil: 2}
	startChain(t, sendChainWorkflow("wf-chain-retry"), replySink{send}, sinks)

	if !waitUntil(t, 20*time.Second, "all three through", func() bool { return sinks["snk-written"].count() >= 3 }) {
		t.Fatalf("written got %d, failed %d", sinks["snk-written"].count(), sinks["snk-failed"].count())
	}
	if n := sinks["snk-failed"].count(); n != 0 {
		t.Errorf("the Failed output got %d record(s) a retry would have sent", n)
	}
}

// A write that fails for good goes down the Failed output, carrying why.
func TestAChainedSinkSendsAFailureDownTheFailedOutput(t *testing.T) {
	sinks := map[string]*pipeSink{"snk-written": {name: "written"}, "snk-failed": {name: "failed"}}
	send := &pipeSink{name: "send", alwaysFail: true}
	startChain(t, sendChainWorkflow("wf-chain-failed"), replySink{send}, sinks)

	if !waitUntil(t, 20*time.Second, "three records on the Failed output", func() bool { return sinks["snk-failed"].count() >= 3 }) {
		t.Fatalf("failed got %d", sinks["snk-failed"].count())
	}
	for _, row := range sinks["snk-failed"].received() {
		sent, _ := row["sent"].(map[string]any)
		if sent["error_code"] != "failed" || sent["attempts"] != 4 || sent["error"] == "" {
			t.Errorf("row = %v; want the error, its code and 4 attempts", row)
		}
	}
	if n := sinks["snk-written"].count(); n != 0 {
		t.Errorf("the Written output got %d record(s) whose write failed", n)
	}
}

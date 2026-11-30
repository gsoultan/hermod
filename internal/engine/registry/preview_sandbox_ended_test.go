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
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/engine/registry/interfaces"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/comm/message"
)

// endRequest ends the preview's request in the middle of the run, the way the
// preview's time limit does when a step before it was slow. It reports the
// node as a success: the run itself goes on, because its nodes run on a
// context of their own.
type endRequest struct{}

// endPreviewRequest is what endRequest calls; set per test.
var endPreviewRequest func()

func (endRequest) Execute(_ context.Context, _ interfaces.NodeContext, _ string, _ *storage.WorkflowNode, msg hermod.Message) ([]hermod.Message, string, error) {
	endPreviewRequest()
	// database/sql rolls the transaction back on a goroutine of its own; give
	// it the moment it takes, as the slow step before the limit did.
	time.Sleep(100 * time.Millisecond)
	msg.Retain()
	return []hermod.Message{msg}, "", nil
}

func init() {
	interfaces.RegisterNodeExecutor("test_end_request", endRequest{})
}

// An Execute SQL step after the preview's request ended used to fail with
//
//	preview: recover from the previous statement's error:
//	sql: transaction has already been committed or rolled back
//
// blaming a statement that had succeeded and never saying the run had ended.
func TestSimulationSQLStepAfterTheRequestEndedSaysWhy(t *testing.T) {
	reg, _ := newSandboxRegistry(t)
	limit := errors.New("the preview ran past its 30s limit")
	request, cancel := context.WithCancelCause(t.Context())
	defer cancel(nil)
	endPreviewRequest = func() { cancel(limit) }
	t.Cleanup(func() { endPreviewRequest = nil })

	wf := storage.Workflow{ID: "sandbox-ended-wf", Nodes: []storage.WorkflowNode{
		{ID: "src", Type: "source", RefID: "src-1"},
		{ID: "t1", Type: "transformation", Config: map[string]any{
			"transType": "execute_sql", "sourceId": "orders-db",
			"queryTemplate": `INSERT INTO orders (code, status) VALUES ({{.code}}, 'new')`,
		}},
		{ID: "slow", Type: "test_end_request"},
		{ID: "t2", Type: "transformation", Config: map[string]any{
			"transType": "execute_sql", "sourceId": "orders-db",
			"queryTemplate": `UPDATE orders SET status = 'paid' WHERE code = {{.code}}`,
		}},
	}, Edges: []storage.WorkflowEdge{
		{ID: "e1", SourceID: "src", TargetID: "t1"},
		{ID: "e2", SourceID: "t1", TargetID: "slow"},
		{ID: "e3", SourceID: "slow", TargetID: "t2"},
	}}

	msg := message.AcquireMessage()
	defer msg.Release()
	msg.SetAfter([]byte(`{"code":"C-1"}`))
	steps, err := reg.SimulateWorkflow(request, wf, SimulationInput{Message: msg, Partial: true})
	if err != nil {
		t.Fatalf("SimulateWorkflow: %v", err)
	}

	if t1 := stepByNode(steps, "t1"); len(t1) != 1 || t1[0].Error != "" {
		t.Fatalf("the first SQL step did not run cleanly: %+v", t1)
	}
	t2 := stepByNode(steps, "t2")
	if len(t2) != 1 || t2[0].Error == "" {
		t.Fatalf("the SQL step after the request ended reported no error: %+v", t2)
	}
	got := t2[0].Error
	if strings.Contains(got, "previous statement") {
		t.Errorf("the error blames a previous statement that succeeded: %q", got)
	}
	if !strings.Contains(got, limit.Error()) {
		t.Errorf("the error does not say why the run's work is gone: %q", got)
	}
}

// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package core

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/engine/registry/interfaces"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/infra/sqlutil"
)

// writerCtx writes through the engine, as the registry does.
type writerCtx struct {
	sinkCtx
	res        interfaces.InlineWrite
	err        error
	wantAnswer []bool
}

func (w *writerCtx) WriteSinkInline(_ context.Context, _, _ string, _ hermod.Message, want bool) (interfaces.InlineWrite, bool, error) {
	w.wantAnswer = append(w.wantAnswer, want)
	return w.res, true, w.err
}

func chainedNode(cfg map[string]any) *storage.WorkflowNode {
	c := map[string]any{"sequential": true, "_chained": true}
	for k, v := range cfg {
		c[k] = v
	}
	return &storage.WorkflowNode{ID: "sink-1", Type: "sink", Config: c}
}

// The write goes through the engine, which retries with the sink's settings;
// the answer lands under the field the workflow named, with the common fields.
func TestAChainedSinkPassesOnItsAnswer(t *testing.T) {
	w := &writerCtx{res: interfaces.InlineWrite{
		Answer:      map[string]any{"message_id": "wamid.1"},
		AnswerField: "sent",
		Attempts:    2,
		Duration:    1500 * time.Millisecond,
	}}
	msg := testMessage(t)

	out, status, err := (&SinkExecutor{}).Execute(t.Context(), w, "wf", chainedNode(map[string]any{"answerField": "receipt"}), msg)
	if err != nil || status != "success" || len(out) != 1 {
		t.Fatalf("out %d, status %q, err %v", len(out), status, err)
	}
	if len(w.wantAnswer) != 1 || !w.wantAnswer[0] {
		t.Fatalf("asked for an answer %v; a chained sink asks", w.wantAnswer)
	}
	got, _ := out[0].Data()["receipt"].(map[string]any)
	if got["message_id"] != "wamid.1" || got["attempts"] != 2 || got["duration_ms"] != int64(1500) || got["written_at"] == nil {
		t.Errorf("answer = %v", got)
	}
	if _, ok := out[0].Data()["sent"]; ok {
		t.Error("the sink's own default was used although the workflow named a field")
	}
}

func TestAChainedSinkUsesItsOwnFieldWhenNoneIsNamed(t *testing.T) {
	w := &writerCtx{res: interfaces.InlineWrite{Answer: map[string]any{"id": 7}, AnswerField: "row", Attempts: 1}}
	out, _, err := (&SinkExecutor{}).Execute(t.Context(), w, "wf", chainedNode(nil), testMessage(t))
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := out[0].Data()["row"].(map[string]any); got["id"] != 7 {
		t.Errorf("row = %v", out[0].Data()["row"])
	}
}

// A sequential sink with nothing after it asks for no answer and adds nothing
// to the record: the answer is built only for a step that reads it.
func TestASinkWithNothingAfterItAddsNoAnswer(t *testing.T) {
	w := &writerCtx{res: interfaces.InlineWrite{AnswerField: "sent", Attempts: 1}}
	msg := testMessage(t)
	before := len(msg.Data())
	out, _, err := (&SinkExecutor{}).Execute(t.Context(), w, "wf", sinkNode(true), msg)
	if err != nil {
		t.Fatal(err)
	}
	if w.wantAnswer[0] || len(out[0].Data()) != before {
		t.Errorf("asked %v, fields %d -> %d", w.wantAnswer, before, len(out[0].Data()))
	}
}

// On a failure the workflow handles, the record carries what went wrong down
// the Failed output, and the traversal logs it once as a warning.
func TestAHandledFailurePassesOnTheError(t *testing.T) {
	w := &writerCtx{res: interfaces.InlineWrite{AnswerField: "sent", Attempts: 3}, err: errors.New("provider timed out")}
	node := chainedNode(map[string]any{"_failed_routed": true})

	out, status, err := (&SinkExecutor{}).Execute(t.Context(), w, "wf", node, testMessage(t))
	if err == nil || status != "error" || len(out) != 1 {
		t.Fatalf("out %d, status %q, err %v", len(out), status, err)
	}
	got, _ := out[0].Data()["sent"].(map[string]any)
	if got["error"] != "provider timed out" || got["error_code"] != "failed" || got["attempts"] != 3 {
		t.Errorf("failure answer = %v", got)
	}
	if len(w.logs) != 0 {
		t.Errorf("logged %v; the traversal logs a handled failure, once", w.logs)
	}
}

// Unhandled, the record goes to the dead letter as it did before: unchanged.
func TestAnUnhandledFailureLeavesTheRecordAlone(t *testing.T) {
	w := &writerCtx{res: interfaces.InlineWrite{AnswerField: "sent", Attempts: 3}, err: errors.New("down")}
	msg := testMessage(t)
	before := len(msg.Data())
	out, _, err := (&SinkExecutor{}).Execute(t.Context(), w, "wf", chainedNode(nil), msg)
	if err == nil || len(out[0].Data()) != before {
		t.Errorf("err %v, fields %d -> %d", err, before, len(out[0].Data()))
	}
	if len(w.logs) != 1 {
		t.Errorf("logs %v; want the one ERROR line as before", w.logs)
	}
}

// previewCtx can show the row a rolled-back write would store.
type previewCtx struct {
	sinkCtx
	answer map[string]any
	err    error
	asked  int
}

func (p *previewCtx) PreviewSinkAnswer(context.Context, string, *storage.WorkflowNode, hermod.Message) (map[string]any, bool, error) {
	p.asked++
	return p.answer, true, p.err
}

// A preview of a continuing sink that can roll a write back shows the real
// answer, not a sample: the steps after a database sink are set up against
// the row's real columns.
func TestAPreviewShowsTheRolledBackAnswer(t *testing.T) {
	p := &previewCtx{answer: map[string]any{"id": int64(7), "status": "new"}}
	ctx := sandboxed(t)
	out, status, err := (&SinkExecutor{}).Execute(ctx, p, "wf", chainedNode(map[string]any{"_answer_field": "row"}), testMessage(t))
	if err != nil || status != "success" {
		t.Fatalf("status %q, err %v", status, err)
	}
	row, _ := out[0].Data()["row"].(map[string]any)
	if row["id"] != int64(7) || row["status"] != "new" || row["preview"] != true {
		t.Errorf("row = %v", row)
	}
}

// A rolled-back write that fails shows the failure the run would meet.
func TestAPreviewShowsARolledBackFailure(t *testing.T) {
	p := &previewCtx{err: errors.New(`duplicate key value violates unique constraint "orders_pkey"`)}
	node := chainedNode(map[string]any{"_answer_field": "row", "_failed_routed": true})
	out, status, err := (&SinkExecutor{}).Execute(sandboxed(t), p, "wf", node, testMessage(t))
	if err == nil || status != "error" {
		t.Fatalf("status %q, err %v", status, err)
	}
	if row, _ := out[0].Data()["row"].(map[string]any); row["error_code"] != "failed" {
		t.Errorf("row = %v", row)
	}
}

// A sink with nothing after it is not previewed against its database.
func TestAPreviewOfASinkWithNothingAfterItDoesNotTouchTheDatabase(t *testing.T) {
	p := &previewCtx{}
	if _, _, err := (&SinkExecutor{}).Execute(sandboxed(t), p, "wf", sinkNode(true), testMessage(t)); err != nil {
		t.Fatal(err)
	}
	if p.asked != 0 {
		t.Errorf("asked the sink %d time(s)", p.asked)
	}
}

func sandboxed(t *testing.T) context.Context {
	t.Helper()
	sb := sqlutil.NewSandbox(t.Context())
	t.Cleanup(func() { _ = sb.Rollback() })
	return sqlutil.WithSandbox(t.Context(), sb)
}

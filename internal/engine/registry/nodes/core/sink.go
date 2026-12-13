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
	"fmt"
	"strings"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/engine/registry/interfaces"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/infra/sqlutil"
)

type SinkExecutor struct{}

func init() {
	interfaces.RegisterNodeExecutor("sink", &SinkExecutor{})
}

func (e *SinkExecutor) Execute(ctx context.Context, nctx interfaces.NodeContext, workflowID string, node *storage.WorkflowNode, msg hermod.Message) ([]hermod.Message, string, error) {
	isSeq, _ := node.Config["sequential"].(bool)
	if !isSeq {
		return []hermod.Message{msg}, "", nil
	}

	// A preview never writes. GetSink answers with the running engine's sink,
	// so a simulation of a live workflow delivered its sample to the real
	// destination. The preview follows the branch a landed write takes.
	if sqlutil.Sandboxed(ctx) {
		return previewWrite(ctx, nctx, workflowID, node, msg)
	}

	chained, _ := node.Config["_chained"].(bool)
	res, ok, err := writeInline(ctx, nctx, workflowID, node.ID, msg, chained)
	if !ok {
		return nil, "error", fmt.Errorf("sink not found: %s", node.ID)
	}
	if err != nil {
		if handled, _ := node.Config["_failed_routed"].(bool); handled {
			// The Failed output takes it from here, and the traversal logs it.
			msg.SetData(answerField(node, res.AnswerField), hermod.FailureAnswer(err, res.Attempts))
			return []hermod.Message{msg}, "error", err
		}
		nctx.BroadcastLog(workflowID, "ERROR", fmt.Sprintf("Sequential sink %s failed: %v", node.ID, err), msg.ID())
		return []hermod.Message{msg}, "error", err
	}
	if chained {
		msg.SetData(answerField(node, res.AnswerField), withCommonAnswer(res))
	}
	return []hermod.Message{msg}, "success", nil
}

// writeInline writes through the engine when the context offers it, so the
// sink's retries apply, and otherwise calls the sink once. A write nothing
// continues after is only the write: no clock reads and no answer lookup.
func writeInline(ctx context.Context, nctx interfaces.NodeContext, workflowID, nodeID string, msg hermod.Message, wantAnswer bool) (interfaces.InlineWrite, bool, error) {
	if w, ok := nctx.(interfaces.InlineSinkWriter); ok {
		return w.WriteSinkInline(ctx, workflowID, nodeID, msg, wantAnswer)
	}
	sink, ok := nctx.GetSink(workflowID, nodeID)
	if !ok {
		return interfaces.InlineWrite{}, false, nil
	}
	res := interfaces.InlineWrite{Attempts: 1}
	if !wantAnswer {
		err := sink.Write(ctx, msg)
		if err != nil {
			res.AnswerField = hermod.AnswerFieldOf(sink)
		}
		return res, true, err
	}
	res.AnswerField = hermod.AnswerFieldOf(sink)
	start := time.Now()
	var err error
	res.Answer, err = hermod.WriteWithAnswer(ctx, sink, msg, true)
	res.Duration = time.Since(start)
	return res, true, err
}

// answerField is the field the node's answer goes under: the one the
// workflow named; else the sink's own, when it has one (live); else its kind
// of sink's, which a preview knows without building the sink; else "answer".
func answerField(node *storage.WorkflowNode, live string) string {
	if f, _ := node.Config["answerField"].(string); strings.TrimSpace(f) != "" {
		return strings.TrimSpace(f)
	}
	if live != "" && live != hermod.DefaultAnswerField {
		return live
	}
	if f, _ := node.Config["_answer_field"].(string); f != "" {
		return f
	}
	return hermod.DefaultAnswerField
}

// withCommonAnswer adds what every sink answers to what this one did.
func withCommonAnswer(res interfaces.InlineWrite) map[string]any {
	answer := make(map[string]any, len(res.Answer)+3)
	for k, v := range res.Answer {
		answer[k] = v
	}
	answer["written_at"] = time.Now().UTC().Format(time.RFC3339Nano)
	answer["attempts"] = res.Attempts
	answer["duration_ms"] = res.Duration.Milliseconds()
	return answer
}

// previewWrite is a continuing sink in a preview: nothing is written, and the
// steps after it get a sample answer in the shape a run gives, or, when the
// preview makes writes fail, the failure a run would pass down the Failed
// output.
func previewWrite(ctx context.Context, nctx interfaces.NodeContext, workflowID string, node *storage.WorkflowNode, msg hermod.Message) ([]hermod.Message, string, error) {
	field := answerField(node, "")
	if hermod.FailsWrites(ctx) {
		if handled, _ := node.Config["_failed_routed"].(bool); handled {
			msg.SetData(field, hermod.FailureAnswer(hermod.ErrPreviewFailure, 1))
		}
		return []hermod.Message{msg}, "error", hermod.ErrPreviewFailure
	}
	chained, _ := node.Config["_chained"].(bool)
	if !chained {
		return []hermod.Message{msg}, "success", nil
	}
	answer, err := previewAnswer(ctx, nctx, workflowID, node, msg)
	if err != nil {
		if handled, _ := node.Config["_failed_routed"].(bool); handled {
			msg.SetData(field, hermod.FailureAnswer(err, 1))
		}
		return []hermod.Message{msg}, "error", err
	}
	answer = withCommonAnswer(interfaces.InlineWrite{Answer: answer, Attempts: 1})
	answer["preview"] = true
	msg.SetData(field, answer)
	return []hermod.Message{msg}, "success", nil
}

// previewAnswer is the answer a preview shows: the one a rolled-back write
// gave, when the sink can do that, else sample values for the keys the sink
// answers with.
func previewAnswer(ctx context.Context, nctx interfaces.NodeContext, workflowID string, node *storage.WorkflowNode, msg hermod.Message) (map[string]any, error) {
	if p, ok := nctx.(interfaces.SinkPreviewer); ok {
		if answer, ok, err := p.PreviewSinkAnswer(ctx, workflowID, node, msg); ok {
			return answer, err
		}
	}
	keys, _ := node.Config["_answer_keys"].([]string)
	sample := make(map[string]any, len(keys))
	for _, k := range keys {
		sample[k] = "preview"
	}
	return sample, nil
}

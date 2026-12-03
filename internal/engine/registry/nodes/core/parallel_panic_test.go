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
	"strings"
	"testing"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/engine/registry/interfaces"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/comm/message"
)

// panickingStepCtx panics in the named step and passes every other one through.
type panickingStepCtx struct {
	interfaces.NodeContext
	panicIn string
}

func (c *panickingStepCtx) ApplyTransformation(_ context.Context, msg hermod.Message, transType string, _ map[string]any) (hermod.Message, error) {
	if transType == c.panicIn {
		panic("transformation bug")
	}
	return msg, nil
}

func (c *panickingStepCtx) ContextWithPipelineSnapshot(ctx context.Context) context.Context {
	return ctx
}

// A parallel pipeline runs each step on a goroutine of its own. The recover
// that turns a node's panic into that record's error sits on the traversal
// goroutine, so it never saw a panic in one of these: it went straight to the
// runtime and took the whole Hermod process down, every workflow with it.
// Now the step's panic is that record's error, like any other node's.
func TestParallelPipeline_StepPanicIsAnErrorNotACrash(t *testing.T) {
	nctx := &panickingStepCtx{panicIn: "mask"}
	msg := message.AcquireMessage()
	defer message.ReleaseMessage(msg)
	node := &storage.WorkflowNode{ID: "n1", Type: "transformation", Config: map[string]any{
		"transType": "parallel_pipeline",
		"steps":     `[{"transType":"rename"},{"transType":"mask"}]`,
	}}

	_, _, err := (&TransformationNode{}).Execute(t.Context(), nctx, "wf-p", node, msg)
	if err == nil {
		t.Fatal("a panicking parallel step returned no error")
	}
	if !strings.Contains(err.Error(), "panic") || !strings.Contains(err.Error(), "mask") {
		t.Fatalf("error %q should say the mask step panicked", err)
	}
}

// A pipeline whose steps were not valid JSON ran no step at all and passed the
// record on untouched, with no error: a pipeline meant to mask a column wrote
// it unmasked while reporting healthy. It is an error now, like a step type
// nothing is registered under.
func TestPipeline_MalformedStepsIsAnError(t *testing.T) {
	for _, transType := range []string{"pipeline", "parallel_pipeline"} {
		t.Run(transType, func(t *testing.T) {
			msg := message.AcquireMessage()
			defer message.ReleaseMessage(msg)
			node := &storage.WorkflowNode{ID: "n1", Type: "transformation", Config: map[string]any{
				"transType": transType,
				"steps":     `[{"transType":"mask",}]`,
			}}
			_, _, err := (&TransformationNode{}).Execute(t.Context(), &panickingStepCtx{}, "wf-p", node, msg)
			if err == nil {
				t.Fatal("malformed steps passed the record through with no error")
			}
		})
	}
}

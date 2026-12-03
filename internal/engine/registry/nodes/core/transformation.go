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
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/engine/registry/interfaces"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/comm/transformer/genai"
)

func init() {
	interfaces.RegisterNodeExecutor("transformation", &TransformationNode{})
}

// TransformationNode handles data transformations.
type TransformationNode struct{}

// Execute runs the configured transformation or pipeline.
func (n *TransformationNode) Execute(ctx context.Context, nctx interfaces.NodeContext, workflowID string, node *storage.WorkflowNode, msg hermod.Message) ([]hermod.Message, string, error) {
	transType, _ := node.Config["transType"].(string)
	// AI steps run in their workflow's scope, which the per-workflow AI
	// spending caps are checked against. Only they read it, and the context
	// value is an allocation per message, so other steps go without.
	// Database steps are named by their workflow, so a database's long
	// queries and what a lookup waited behind say whose they are. Set before
	// the pipeline branches so a pipeline's own steps carry it too, and only
	// where it is read, for the same reason as the AI scope below.
	if namesItsWorkflow(transType) {
		ctx = context.WithValue(ctx, hermod.StepWorkflowKey, workflowID)
	}
	if transType == "pipeline" || transType == "parallel_pipeline" || strings.HasPrefix(transType, "ai_") {
		ctx = genai.WithWorkflow(ctx, workflowID)
	}
	if transType == "pipeline" {
		return n.runPipeline(ctx, nctx, node, msg)
	}
	if transType == "parallel_pipeline" {
		return n.runParallelPipeline(ctx, nctx, node, msg)
	}

	// Optimization: Avoid cloning here as the message is already either a clone
	// or owned by this traversal path. ApplyTransformation will handle its own
	// internal logic.
	tctx := context.WithValue(ctx, hermod.NodeIDKey, node.ID)
	// The Predict node's calls are logged with the workflow that made them.
	// Only for it: other transformers that read WorkflowIDKey key their state
	// by it, and setting it for them would move that state.
	if transType == "ml_predict" {
		tctx = context.WithValue(tctx, hermod.WorkflowIDKey, workflowID)
	}
	res, err := nctx.ApplyTransformation(tctx, msg, transType, node.Config)
	if err != nil {
		// A busy answer the engine will wait out is not an error yet: the
		// step is waiting its turn, and the live view should not show it
		// failing.
		if _, waits := hermod.BusyWaiterFrom(ctx); !waits || !errors.Is(err, hermod.ErrBusy) {
			nctx.BroadcastLiveMessage(workflowID, node.ID, msg, true, err.Error())
		}
		return nil, "", err
	}
	if res == nil {
		return nil, "", nil
	}
	return []hermod.Message{res}, "", nil
}

func (n *TransformationNode) runPipeline(ctx context.Context, nctx interfaces.NodeContext, node *storage.WorkflowNode, msg hermod.Message) ([]hermod.Message, string, error) {
	var steps []map[string]any
	if cached, ok := node.Config["_parsed_steps"].([]map[string]any); ok {
		steps = cached
	} else {
		var err error
		if steps, err = pipelineSteps(node); err != nil {
			return nil, "", err
		}
	}

	current := msg
	pctx := nctx.ContextWithPipelineSnapshot(ctx)
	for _, step := range steps {
		st, _ := step["transType"].(string)
		var err error
		current, err = nctx.ApplyTransformation(pctx, current, st, step)
		if err != nil {
			return nil, "", err
		}
		if current == nil {
			return nil, "", nil
		}
	}
	return []hermod.Message{current}, "", nil
}

// pipelineSteps parses a pipeline node's steps. Malformed steps used to be
// ignored: the pipeline ran no step and passed the record on untouched, so a
// pipeline meant to mask a column wrote it unmasked while reporting healthy.
// No steps at all is still a pass-through.
func pipelineSteps(node *storage.WorkflowNode) ([]map[string]any, error) {
	stepsStr, _ := node.Config["steps"].(string)
	if strings.TrimSpace(stepsStr) == "" {
		return nil, nil
	}
	var steps []map[string]any
	if err := json.Unmarshal([]byte(stepsStr), &steps); err != nil {
		return nil, fmt.Errorf("pipeline node %s: its steps are not valid JSON: %w", node.ID, err)
	}
	return steps, nil
}

func (n *TransformationNode) runParallelPipeline(ctx context.Context, nctx interfaces.NodeContext, node *storage.WorkflowNode, msg hermod.Message) ([]hermod.Message, string, error) {
	var steps []map[string]any
	if cached, ok := node.Config["_parsed_steps"].([]map[string]any); ok {
		steps = cached
	} else {
		var err error
		if steps, err = pipelineSteps(node); err != nil {
			return nil, "", err
		}
	}

	if len(steps) == 0 {
		return []hermod.Message{msg}, "", nil
	}

	results := make([]hermod.Message, len(steps))
	errs := make([]error, len(steps))
	var wg sync.WaitGroup

	for i, step := range steps {
		wg.Add(1)
		go func(i int, step map[string]any) {
			defer wg.Done()
			st, _ := step["transType"].(string)
			// This goroutine is outside the traversal's recover: a panic here
			// used to reach the runtime and end the whole process. It is this
			// record's error instead, as it would be for a step run in line.
			defer func() {
				if p := recover(); p != nil {
					errs[i] = fmt.Errorf("parallel step %d (%s) panicked: %v", i, st, p)
				}
			}()
			// Each parallel step gets its own clone of the message
			mClone := msg.Clone()
			defer mClone.Release()

			res, err := nctx.ApplyTransformation(ctx, mClone, st, step)
			if err != nil {
				errs[i] = err
				return
			}
			if res != nil {
				res.Retain()
				results[i] = res
			}
		}(i, step)
	}

	wg.Wait()

	// Check for errors
	for _, err := range errs {
		if err != nil {
			// Release all gathered messages
			for _, r := range results {
				if r != nil {
					r.Release()
				}
			}
			return nil, "", err
		}
	}

	// Merge all results into a single message
	// We use the first non-nil result as the base, then merge others.
	var merged hermod.Message
	for _, r := range results {
		if r == nil {
			continue
		}
		if merged == nil {
			merged = r
		} else {
			// Basic merge of data maps
			for k, v := range r.Data() {
				merged.SetData(k, v)
			}
			r.Release()
		}
	}

	if merged == nil {
		return nil, "", nil
	}

	return []hermod.Message{merged}, "", nil
}

// namesItsWorkflow reports whether a step reads hermod.StepWorkflowKey: the
// steps that run queries Hermod tracks per database, and pipelines, whose own
// steps may be such.
func namesItsWorkflow(transType string) bool {
	switch transType {
	case "db_lookup", "execute_sql", "pipeline", "parallel_pipeline":
		return true
	}
	return false
}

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
	"fmt"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/engine/registry/nodes/reliability"

	"github.com/gsoultan/hermod/internal/engine/registry/interfaces"
	"github.com/gsoultan/hermod/internal/factory"
	"github.com/gsoultan/hermod/internal/storage"
	pkgengine "github.com/gsoultan/hermod/pkg/engine"
)

func (r *Registry) BroadcastLiveMessage(workflowID, nodeID string, msg hermod.Message, isError bool, errMsg string) {
	r.broadcastLiveMessageFromHermod(workflowID, nodeID, msg, isError, errMsg)
}

func (r *Registry) ApplyTransformation(ctx context.Context, msg hermod.Message, transType string, config map[string]any) (hermod.Message, error) {
	return r.applyTransformation(ctx, msg, transType, config)
}

// ContextWithPipelineSnapshot returns a new context with a shared snapshot pointer
// for optimizing transformation pipelines by reducing redundant ToMap() calls.
func (r *Registry) ContextWithPipelineSnapshot(ctx context.Context) context.Context {
	var lastSnapshot map[string]any
	return context.WithValue(ctx, hermod.LastTraceSnapshotKey, &lastSnapshot)
}

func (r *Registry) EvaluateConditions(msg hermod.Message, conditions []map[string]any) bool {
	return r.evaluateConditions(msg, conditions)
}

func (r *Registry) Storage() interfaces.RegistryStorage {
	return r.store()
}

func (r *Registry) StateStore() hermod.StateStore {
	return r.stateStore
}

func (r *Registry) GetNodeState(key string) (any, bool) {
	r.nodeStatesMu.Lock()
	defer r.nodeStatesMu.Unlock()
	val, ok := r.nodeStates[key]
	return val, ok
}

// maxNodeStates bounds the in-memory node state map so it cannot grow without
// limit. Node state is best-effort scratch storage; when the cap is reached the
// oldest-style growth is curbed by dropping an arbitrary existing entry.
const maxNodeStates = 10000

func (r *Registry) SetNodeState(key string, val any) {
	r.nodeStatesMu.Lock()
	defer r.nodeStatesMu.Unlock()
	if _, exists := r.nodeStates[key]; !exists && len(r.nodeStates) >= maxNodeStates {
		for k := range r.nodeStates {
			delete(r.nodeStates, k)
			break
		}
	}
	r.nodeStates[key] = val
}

func (r *Registry) UpdateNodeState(ctx context.Context, workflowID, nodeID string, state any) error {
	if r.store() == nil {
		return nil
	}
	return r.store().UpdateNodeState(ctx, workflowID, nodeID, state)
}

func (r *Registry) GetNodeStates(ctx context.Context, workflowID string) (map[string]any, error) {
	if r.store() == nil {
		return make(map[string]any), nil
	}
	return r.store().GetNodeStates(ctx, workflowID)
}

func (r *Registry) GetSink(workflowID, nodeID string) (hermod.Sink, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ae, ok := r.engines[workflowID]
	if !ok {
		return nil, false
	}
	idx, ok := ae.sinkNodeToIndex[nodeID]
	if !ok || idx < 0 || idx >= len(ae.sinks) {
		return nil, false
	}
	return ae.sinks[idx], true
}

var _ interfaces.InlineSinkWriter = (*Registry)(nil)

// WriteSinkInline writes msg through the running engine's sink for nodeID,
// with that sink's retry settings. It implements interfaces.InlineSinkWriter.
func (r *Registry) WriteSinkInline(ctx context.Context, workflowID, nodeID string, msg hermod.Message, wantAnswer bool) (interfaces.InlineWrite, bool, error) {
	if ws, ok := ctx.Value(walkSinksKey{}).(*walkSinks); ok {
		return ws.write(ctx, nodeID, msg, wantAnswer)
	}
	r.mu.Lock()
	ae, ok := r.engines[workflowID]
	var idx int
	if ok {
		idx, ok = ae.sinkNodeToIndex[nodeID]
		ok = ok && ae.engine != nil && idx >= 0 && idx < len(ae.sinks)
	}
	r.mu.Unlock()
	if !ok {
		return interfaces.InlineWrite{}, false, nil
	}
	res, err := ae.engine.WriteInline(ctx, idx, msg, wantAnswer)
	out := interfaces.InlineWrite{Answer: res.Answer, Attempts: res.Attempts, Duration: res.Duration}
	// Only an answer, or a failure some output takes, goes under a field.
	if wantAnswer || err != nil {
		out.AnswerField = hermod.AnswerFieldOf(ae.sinks[idx])
	}
	return out, true, err
}

var _ interfaces.SinkPreviewer = (*Registry)(nil)

// previewWriteTimeout bounds a preview's rolled-back write, connection
// included: a preview must not hang on a database that does not answer.
const previewWriteTimeout = 15 * time.Second

// PreviewSinkAnswer builds node's sink, writes msg in a transaction it rolls
// back, and returns the row the database would have stored. It implements
// interfaces.SinkPreviewer. ok is false for a sink that cannot do this.
func (r *Registry) PreviewSinkAnswer(ctx context.Context, _ string, node *storage.WorkflowNode, msg hermod.Message) (map[string]any, bool, error) {
	if node == nil || node.RefID == "" || r.store() == nil {
		return nil, false, nil
	}
	ctx, cancel := context.WithTimeout(ctx, previewWriteTimeout)
	defer cancel()
	dbSnk, err := r.GetSinkConfig(ctx, node.RefID)
	if err != nil || !previewedByWrite[dbSnk.Type] {
		return nil, false, nil
	}
	// A preview runs in the workflow's vhost (the seed message carries it);
	// it writes through no other vhost's connection.
	if scoped, ok := msg.(hermod.VHostScoped); ok && scoped.VHost() != "" && dbSnk.VHost != "" && scoped.VHost() != dbSnk.VHost {
		return nil, true, fmt.Errorf("sink %s belongs to another vhost", dbSnk.ID)
	}
	resolved, err := r.resolveSecrets(ctx, dbSnk.VHost, dbSnk.Config)
	if err != nil {
		return nil, true, err
	}
	snk, err := factory.CreateSinkForPreview(factory.SinkConfig{ID: dbSnk.ID, Type: dbSnk.Type, VHost: dbSnk.VHost, Config: resolved})
	if err != nil {
		return nil, true, err
	}
	defer func() { _ = snk.Close() }()
	p, ok := snk.(hermod.PreviewingSink)
	if !ok {
		return nil, false, nil
	}
	answer, err := p.PreviewAnswer(ctx, msg)
	return hermod.CapAnswer(answer), true, err
}

type walkSinksKey struct{}

// walkSinks are the sinks a walk outside the engine opened (a resumed
// approval or wait, a dead-letter replay, Run now). A continuing sink node on
// such a walk writes through them, not through the running engine, whose
// sinks the walk does not use for anything else.
type walkSinks struct {
	sinks  []hermod.Sink
	byNode map[string]int
}

func withWalkSinks(ctx context.Context, sinks []hermod.Sink, byNode map[string]int) context.Context {
	return context.WithValue(ctx, walkSinksKey{}, &walkSinks{sinks: sinks, byNode: byNode})
}

// write is one attempt, as every write on such a walk is.
func (w *walkSinks) write(ctx context.Context, nodeID string, msg hermod.Message, wantAnswer bool) (interfaces.InlineWrite, bool, error) {
	idx, ok := w.byNode[nodeID]
	if !ok || idx < 0 || idx >= len(w.sinks) {
		return interfaces.InlineWrite{}, false, nil
	}
	msg.SetMetadata(hermod.MetaSinkNode, nodeID)
	start := time.Now()
	answer, err := hermod.WriteWithAnswer(ctx, w.sinks[idx], msg, wantAnswer)
	return interfaces.InlineWrite{
		Answer:      answer,
		AnswerField: hermod.AnswerFieldOf(w.sinks[idx]),
		Attempts:    1,
		Duration:    time.Since(start),
	}, true, err
}

// RecordCircuitBreakerFailure counts a downstream failure against a circuit
// breaker node.
//
// The breaker reads this count and opens once it passes its threshold. Nothing
// incremented it before, so a node offered in the editor as "Stop flow on
// failure threshold" always reported success however broken the downstream was
// — a control that cannot fire, which is worse than no control because someone
// believes it is there.
//
// The registry is the natural place for this: it already holds node state and
// is what the traversal has a handle on.
func (r *Registry) RecordCircuitBreakerFailure(workflowID, breakerNodeID string) {
	if breakerNodeID == "" {
		return
	}
	(&reliability.CircuitBreakerExecutor{}).RecordFailure(r, breakerNodeID)
	r.BroadcastLog(workflowID, "WARN",
		"Circuit breaker "+breakerNodeID+" recorded a downstream failure", "")
}

// liveEngine returns the running engine for a workflow, or nil when it is not
// running on this worker. The resume paths use it to reach the dead-letter sink;
// nil is an ordinary outcome, not an error.
func (r *Registry) liveEngine(workflowID string) *pkgengine.Engine {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if ae, ok := r.engines[workflowID]; ok && ae != nil {
		return ae.engine
	}
	return nil
}

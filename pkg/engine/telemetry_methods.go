// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package engine

import (
	"context"
	"hash/fnv"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/engine/telemetry"
)

// WillTrace reports whether a step recorded for this message would be kept.
//
// Callers that have to build a payload snapshot *before* the work they are
// tracing need this: without it they pay a ToMap() per message on a workflow
// whose tracing is off, which is the common case.
func (e *Engine) WillTrace(msg hermod.Message) bool {
	if e.traceRecorder == nil || e.config.TraceSampleRate <= 0 || msg == nil {
		return false
	}
	if e.config.TraceSampleRate >= 1.0 {
		return true
	}
	// Deterministic sampling based on message ID: a sampled message is traced
	// at every step or at none, never half a trace.
	h := fnv.New32a()
	_, _ = h.Write([]byte(msg.ID()))
	return float64(h.Sum32())/float64(0xFFFFFFFF) <= e.config.TraceSampleRate
}

func (e *Engine) RecordTraceStep(ctx context.Context, msg hermod.Message, nodeID string, start time.Time, before map[string]any, err error) {
	e.recordTraceStep(msg, nodeID, start, before, nil, err)
}

// RecordTraceStepSnapshot records a step whose payload was captured earlier,
// for a caller whose work mutates the message it is tracing.
//
// The router is why this exists. For a node-graph workflow the engine's router
// *is* the traversal — setupWorkflowRouter walks the whole DAG inside it — so a
// snapshot taken when it returns is the pipeline's output, while the step's
// timestamp is when routing began. The viewer orders steps by timestamp and
// rebuilds each "before" from the previous "after", so the two together put the
// final payload between the message arriving and the first node running.
//
// Pass the snapshot taken before the work started and the halves agree. Guard
// the capture with WillTrace so an untraced workflow pays nothing.
func (e *Engine) RecordTraceStepSnapshot(ctx context.Context, msg hermod.Message, nodeID string, start time.Time, before, after map[string]any, err error) {
	e.recordTraceStep(msg, nodeID, start, before, after, err)
}

// RecordCompletedTraceStep records a step whose payload is the *result* of the
// work, stamped with the moment that work finished rather than the moment it
// began. Duration still spans the whole of it.
//
// This is for a caller whose work records trace steps of its own. A node step
// carries the node's output, but a `pipeline` node's steps each record again
// under their transType at their own, later timestamps — so a start-stamped
// parent sorted ahead of its own children while holding what they produced.
// Because GetMessageTrace rebuilds each "before" from the previous step's
// "after", the first child was then shown as having been handed a field it had
// not computed yet, and its own "after" read as having deleted it.
//
// The same disagreement in the router is what RecordTraceStepSnapshot fixes,
// from the other side: the router is not a transformation, so it moves its
// payload back to its timestamp. A node *is* one, so it moves its timestamp
// forward to its payload.
func (e *Engine) RecordCompletedTraceStep(ctx context.Context, msg hermod.Message, nodeID string, start, done time.Time, before map[string]any, err error) {
	e.recordTraceStepAt(msg, nodeID, start, done, before, nil, err, hermod.StepWaitFrom(ctx), hermod.StepPicturesFrom(ctx))
}

func (e *Engine) recordTraceStep(msg hermod.Message, nodeID string, start time.Time, before, after map[string]any, err error) {
	e.recordTraceStepAt(msg, nodeID, start, start, before, after, err, nil, nil)
}

func (e *Engine) recordTraceStepAt(msg hermod.Message, nodeID string, start, at time.Time, before, after map[string]any, err error, wait *hermod.StepWait, pictures []hermod.Picture) {
	if !e.WillTrace(msg) {
		return
	}

	// The payload comes from the message, never from a cache.
	//
	// This used to prefer a snapshot stashed in the context under
	// hermod.LastTraceSnapshotKey. It never fired: both producers of that key
	// live in the registry and neither context reaches here, measured at zero
	// hits across the repo's short suite. It could not have been made safe
	// either, because it had no way to tell whether the cached payload belonged
	// to this message or this moment — the one thing a trace step must get
	// right. A caller that genuinely has the payload already passes it as
	// `after` via RecordTraceStepSnapshot, which is explicit about whose it is.
	if after == nil {
		after = msg.ToMap()
	}

	// Lineage Tracking. Read the one key rather than cloning the whole
	// metadata map to index it once.
	lineage, _ := hermod.MetadataValue(msg, "_hermod_lineage")
	if lineage == "" {
		lineage = nodeID
	} else {
		lineage += " -> " + nodeID
	}
	msg.SetMetadata("_hermod_lineage", lineage)

	step := hermod.TraceStep{
		NodeID:    nodeID,
		Timestamp: at,
		Duration:  time.Since(start),
		Before:    before,
		After:     after,
		Lineage:   lineage,
		Wait:      wait,
		Pictures:  pictures,
	}
	if err != nil {
		step.Error = err.Error()
		step.Diagnosis = hermod.DiagnosisOf(err)
	}

	// One goroutine and one five-second timer, per node, per message, with
	// nothing bounding either. That is free at the default TraceSampleRate of
	// 0 because WillTrace returned above — but tracing gets switched on
	// exactly when a workflow is busy and someone is trying to understand it,
	// and a five-node graph at 50k msgs/s is 250k goroutines and 250k timers
	// outstanding against a recorder writing to PostgreSQL.
	//
	// So the recorder gets a fixed number of slots and a step that cannot get
	// one is dropped. Trace fidelity is the right thing to lose here: the
	// alternative is the process. internal/engine/registry made the same call
	// for its own trace recording, with the same shape.
	if !e.acquireTraceSlot() {
		traceStepsDropped.Add(1)
		return
	}

	msg.Retain()
	go func() {
		defer e.releaseTraceSlot()
		defer msg.Release()
		// Detached from the caller's context so recording still completes when
		// the message finishes processing, but bounded so a wedged recorder
		// cannot hold a slot for ever. Armed here rather than above so a
		// dropped step never creates a timer at all.
		recordCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		e.traceRecorder.RecordStep(recordCtx, e.workflowID, msg.ID(), step)
	}()
}

// maxConcurrentTraceRecords is how many trace steps may be in flight at once.
//
// Sized for a recorder that keeps up: steps are handed over in microseconds
// and a healthy recorder never fills this. It only binds when the recorder has
// stalled, which is the case it exists for.
const maxConcurrentTraceRecords = 256

// traceStepsDropped counts steps discarded because every slot was busy. A
// non-zero value means traces have holes and the recorder is the bottleneck —
// it is a capacity signal, not a bug in the pipeline being traced.
var traceStepsDropped atomic.Int64

// TraceStepsDroppedCount reports how many trace steps were discarded because
// the recorder could not keep up.
func TraceStepsDroppedCount() int64 { return traceStepsDropped.Load() }

// ResetTraceStepsDroppedCount zeroes the counter, for tests.
func ResetTraceStepsDroppedCount() { traceStepsDropped.Store(0) }

func (e *Engine) acquireTraceSlot() bool {
	e.traceSlotsOnce.Do(func() {
		e.traceSlots = make(chan struct{}, maxConcurrentTraceRecords)
	})
	select {
	case e.traceSlots <- struct{}{}:
		return true
	default:
		return false
	}
}

func (e *Engine) releaseTraceSlot() { <-e.traceSlots }

func (e *Engine) UpdateNodeMetric(nodeID string, count uint64) {
	e.statusTracker.UpdateNodeMetric(nodeID, count)
}

func (e *Engine) UpdateNodeErrorMetric(nodeID string, count uint64) {
	e.statusTracker.UpdateNodeErrorMetric(nodeID, count)
}

// UpdateNodeSample stores the latest payload sample for a node. Callers must
// pass an independent map (e.g. produced by Registry.getConsistentData) that is
// not mutated afterwards; the value is stored as-is to avoid an extra
// full-payload JSON round-trip on every message.
func (e *Engine) UpdateNodeSample(nodeID string, data map[string]any) {
	e.statusTracker.UpdateNodeSample(nodeID, data)
}

// Runs is the tracker of the workflow's runs, which the status frame carries.
func (e *Engine) Runs() *telemetry.RunTracker {
	return e.statusTracker.Runs()
}

// NodeStats returns the live counters for a workflow node. Resolve it once and
// keep it: updating it is lock- and allocation-free.
func (e *Engine) NodeStats(nodeID string) *telemetry.NodeStats {
	return e.statusTracker.NodeStats(nodeID)
}

// NodeLatencyHistograms returns each node's run-time histogram since the
// engine started.
func (e *Engine) NodeLatencyHistograms() map[string]telemetry.LatencyHistogram {
	return e.statusTracker.NodeLatencyHistograms()
}

// EdgeCounter returns the message counter for the edge source -> target.
// Resolve it once and keep it: adding to it builds no key.
func (e *Engine) EdgeCounter(sourceNodeID, targetNodeID string) *atomic.Uint64 {
	return e.statusTracker.EdgeCounter(sourceNodeID, targetNodeID)
}

// EdgeIDCounter returns the message counter for one canvas edge, by its ID.
// Resolve it once and keep it: adding to it builds no key.
func (e *Engine) EdgeIDCounter(edgeID string) *atomic.Uint64 {
	return e.statusTracker.EdgeIDCounter(edgeID)
}

func (e *Engine) UpdateEdgeMetric(sourceNodeID string, targetNodeID string, count uint64) {
	e.statusTracker.UpdateEdgeMetric(sourceNodeID, targetNodeID, count)
}

func (e *Engine) adaptiveThrottle(ctx context.Context, duration time.Duration) {
	// The average is reported in every status frame, so it is kept whether
	// or not adaptive throughput is on; only the throttling below is optional.
	e.statusTracker.UpdateLatency(duration)

	if !e.config.AdaptiveThroughput {
		return
	}

	// Adjust polling interval every 5s based on latency and memory.
	//
	// Up to MaxInflight workers run this concurrently, so the window is
	// claimed with a compare-and-swap: exactly one of the workers that see it
	// expired performs the adjustment. A plain read-then-write let several
	// through together, each adding its own throttle step.
	now := time.Now().UnixNano()
	last := e.lastPollAdjust.Load()
	if now-last < int64(5*time.Second) {
		return
	}
	if !e.lastPollAdjust.CompareAndSwap(last, now) {
		return
	}

	// Check memory pressure
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	memoryPressure := e.config.MaxMemoryMB > 0 && mem.Alloc > e.config.MaxMemoryMB*1024*1024

	_, _, _, _, _, _, latencyAvg, _ := e.statusTracker.GetStatus()

	// If latency is high (>500ms) or memory is high, slow down polling
	if latencyAvg > 500*time.Millisecond || memoryPressure {
		e.mu.Lock()
		e.throttleDelay += 100 * time.Millisecond
		if e.throttleDelay > 10*time.Second {
			e.throttleDelay = 10 * time.Second
		}
		delay := e.throttleDelay
		e.mu.Unlock()

		reason := "high latency"
		if memoryPressure {
			reason = "memory pressure"
		}
		e.logger.Warn("Adaptive throughput: throttling ingestion",
			"reason", reason,
			"avg_latency", latencyAvg.String(),
			"mem_alloc_mb", mem.Alloc/1024/1024,
			"throttle_delay", delay.String(),
			"workflow_id", e.workflowID)
	} else if latencyAvg < 100*time.Millisecond {
		e.mu.Lock()
		if e.throttleDelay > 0 {
			e.throttleDelay -= 100 * time.Millisecond
			if e.throttleDelay < 0 {
				e.throttleDelay = 0
			}
		}
		e.mu.Unlock()
	}
}

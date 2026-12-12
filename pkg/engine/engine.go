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
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/governance"
	"github.com/gsoultan/hermod/pkg/engine/config"
	"github.com/gsoultan/hermod/pkg/engine/source"
	"github.com/gsoultan/hermod/pkg/engine/telemetry"
	"github.com/gsoultan/hermod/pkg/infra/schema"
	"go.opentelemetry.io/otel"
)

var tracer = otel.Tracer("hermod-engine")

// Engine orchestrates the data flow from Source to Sinks.
// It acts as a Facade, delegating complex tasks to internal components.
type Engine struct {
	source         hermod.Source
	sinks          []hermod.Sink
	buffer         hermod.Producer // Using Producer as a buffer
	logger         hermod.Logger
	config         config.Config
	sinkConfigs    []config.SinkConfig
	sourceConfig   config.SourceConfig
	deadLetterSink hermod.Sink
	// onDeadLetter hears every message the dead-letter sink took. Set before
	// Start, like the sink itself.
	onDeadLetter DeadLetterObserver
	// onDelivered hears every message a sink took. Set before Start.
	onDelivered DeliveredObserver
	// onFailure hears every message a step or a sink failed for good. Set
	// before Start.
	onFailure     FailureObserver
	router        RouterFunc
	validator     schema.Validator
	traceRecorder hermod.TraceRecorder
	outboxStore   hermod.OutboxStorage
	dqScorer      *governance.Scorer

	workflowID string
	// vhost is the workflow's vhost; see SetVHost.
	vhost     string
	sourceID  string
	sinkIDs   []string
	sinkTypes []string

	onStatusChange func(telemetry.StatusUpdate)
	// changesMissing is the gap the source last reported; nil when none.
	changesMissing atomic.Pointer[hermod.ChangesMissing]
	// onStall is the supervisor hook: see SetOnStall.
	onStall func(reason string)
	// unroutableCount/unroutableLastLog track messages acknowledged with no sink
	// resolved — silent data loss until it is reported.
	unroutableCount   atomic.Int64
	unroutableLastLog atomic.Pointer[time.Time]

	// sourceMu guards source alone. DrainDLQ swaps the source for a
	// PrioritySource while the read loop is using it, so every read of the
	// field has to agree on a lock — see currentSource. It is deliberately not
	// e.mu: the read loop touches the source on every message, and sharing the
	// engine-wide lock for that would serialise the pipeline behind it.
	sourceMu sync.RWMutex

	// Internal state tracking (Facade components)
	statusTracker *telemetry.StatusTracker
	mu            sync.RWMutex
	runner        *Runner

	// Async Sink Writers
	sinkWriters []*sinkWriter

	// Checkpointing
	checkpointHandler func(ctx context.Context, sourceState map[string]string) error
	checkpointMu      sync.Mutex
	inCheckpoint      bool
	checkpoint        *CheckpointManager

	// In-flight message tracking for draining
	inFlightSem chan struct{}

	// busy tracks writes waiting out a destination that answered busy
	// (busy.go): how many answers there have been, which the stall watchdog
	// counts as signs of life, and which sinks are being waited for now.
	busy busyWaits

	// traceSlots bounds the goroutines recording trace steps. Created on
	// first use so an Engine built without NewEngine still gets one.
	traceSlots     chan struct{}
	traceSlotsOnce sync.Once
	inFlightWg     sync.WaitGroup

	// Adaptive Throughput. lastPollAdjust is the UnixNano of the last
	// adjustment; it is claimed with a CAS because adaptiveThrottle runs on
	// every worker concurrently (see adaptiveThrottle).
	lastPollAdjust atomic.Int64
	throttleDelay  time.Duration

	// stopMu protects hard-stop sequences
	stopMu  sync.Mutex
	stopped bool

	// Safe Mode (divert to DLQ)
	safeModeMu sync.RWMutex
	safeMode   bool

	// Node-level backpressure
	nodeSemsMu sync.RWMutex
	nodeSems   map[string]chan struct{}

	// outcomes is the workflow log's summary of what became of its messages.
	outcomes *outcomeReport

	// halts is the pause on a failed message, when the workflow pauses on one
	// (halt.go).
	halts halts
	// pauses totals the time spent in those pauses, which processingTime
	// leaves out of a message's latency.
	pauses pauseClock
}

func NewEngine(source hermod.Source, sinks []hermod.Sink, buffer hermod.Producer) *Engine {
	e := &Engine{
		source:        source,
		sinks:         sinks,
		buffer:        buffer,
		logger:        telemetry.NewDefaultLogger(),
		config:        config.DefaultConfig(),
		statusTracker: telemetry.NewStatusTracker(),
		dqScorer:      governance.NewScorer(),
		outcomes:      newOutcomeReport(),
	}
	// initialize inflight semaphore using configured cap
	capSize := e.config.MaxInflight
	if capSize <= 0 {
		capSize = 128
	}
	e.inFlightSem = make(chan struct{}, capSize)
	e.runner = NewRunner(e)
	e.checkpoint = NewCheckpointManager(e, nil)
	return e
}

// SetConfig sets the configuration for the engine.
func (e *Engine) SetConfig(cfg config.Config) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.config = cfg

	// Resize inflight semaphore if empty
	if e.inFlightSem != nil && len(e.inFlightSem) == 0 {
		capSize := e.config.MaxInflight
		if capSize <= 0 {
			capSize = 128
		}
		e.inFlightSem = make(chan struct{}, capSize)
	}
}

// snapshotSinkWriters returns the current sink-writer slice header under stopMu.
// The slice is published once during startup (runner.Start); reading it under
// the lifecycle lock guarantees callers observe the fully-initialized slice and
// never race with that publish.
func (e *Engine) snapshotSinkWriters() []*sinkWriter {
	e.stopMu.Lock()
	defer e.stopMu.Unlock()
	return e.sinkWriters
}

func (e *Engine) SetSinkConfigs(configs []config.SinkConfig) {
	e.mu.Lock()
	e.sinkConfigs = configs
	e.mu.Unlock()

	// Update active sink writers
	for i, sw := range e.snapshotSinkWriters() {
		if i < len(configs) {
			sw.updateMu.Lock()
			sw.config = configs[i]
			batchSize := max(configs[i].BatchSize, 1)
			sw.currentBatchSize.Store(int64(batchSize))
			sw.batchTimeout = configs[i].BatchTimeout
			if sw.batchTimeout == 0 {
				sw.batchTimeout = 100 * time.Millisecond
			}
			sw.updateMu.Unlock()
		}
	}
}

func (e *Engine) GetSinkConfigs() []config.SinkConfig {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.sinkConfigs
}

func (e *Engine) UpdateSinkConfig(sinkID string, update func(*config.SinkConfig)) {
	e.mu.Lock()
	defer e.mu.Unlock()

	for i := range e.sinkConfigs {
		if i >= len(e.sinkIDs) {
			break
		}
		if e.sinkIDs[i] == sinkID {
			update(&e.sinkConfigs[i])

			// Also update the writer if it exists
			for _, sw := range e.snapshotSinkWriters() {
				if sw.sinkID == sinkID {
					sw.updateMu.Lock()
					sw.config = e.sinkConfigs[i]
					batchSize := max(e.sinkConfigs[i].BatchSize, 1)
					sw.currentBatchSize.Store(int64(batchSize))
					sw.batchTimeout = e.sinkConfigs[i].BatchTimeout
					if sw.batchTimeout == 0 {
						sw.batchTimeout = 100 * time.Millisecond
					}
					sw.updateMu.Unlock()
				}
			}
			return
		}
	}
}

func (e *Engine) SetSourceConfig(cfg config.SourceConfig) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.sourceConfig = cfg
}

func (e *Engine) SetLogger(l hermod.Logger) {
	e.logger = l
	if l != nil {
		if s, ok := e.currentSource().(hermod.Loggable); ok {
			s.SetLogger(l)
		}
		for _, snk := range e.sinks {
			if sl, ok := snk.(hermod.Loggable); ok {
				sl.SetLogger(l)
			}
		}
		if dl, ok := e.deadLetterSink.(hermod.Loggable); ok {
			dl.SetLogger(l)
		}
	}
}

func (e *Engine) SetRouter(r RouterFunc) {
	e.router = r
}

func (e *Engine) SetValidator(v schema.Validator) {
	e.validator = v
}

func (e *Engine) SetTraceRecorder(tr hermod.TraceRecorder) {
	e.traceRecorder = tr
}

// SetOnStall registers a supervisor for this engine. The watchdog calls it once
// per stall episode, on its own goroutine, when the pipeline is holding work it
// has stopped completing.
//
// This exists because a data pipeline has many ways to wedge and only one
// reliable cure. Three separate wedge causes were found and fixed by hand (a
// double-pooled pendingMessage, a circuit-breaker self-deadlock, a source that
// retired itself silently) and the symptom still recurred. Restarting the
// workflow recovered it every time, losing nothing, because the replication
// slot holds un-acknowledged WAL until the new engine re-reads it. So rather
// than assume the last bug was the last bug, supervise: detect the stall and
// rebuild the engine, the way a process supervisor or a liveness probe would.
func (e *Engine) SetOnStall(fn func(reason string)) {
	e.onStall = fn
}

func (e *Engine) SetOnStatusChange(fn func(telemetry.StatusUpdate)) {
	e.onStatusChange = fn
}

func (e *Engine) SetCheckpointHandler(fn func(context.Context, map[string]string) error) {
	e.checkpointHandler = fn
	if e.checkpoint != nil {
		e.checkpoint.handler = fn
	}
}

func (e *Engine) SetWorkflowID(id string) {
	e.workflowID = id
}

// SetVHost tells the engine which vhost its workflow belongs to. Every message
// it reads is marked with it, so secret() answers from that vhost's secrets.
func (e *Engine) SetVHost(vhost string) {
	e.vhost = vhost
}

func (e *Engine) SetSourceID(id string) {
	e.sourceID = id
}

func (e *Engine) SetSinkIDs(ids []string) {
	e.sinkIDs = ids
}

func (e *Engine) SetIDs(workflowID string, sourceID string, sinkIDs []string) {
	e.workflowID = workflowID
	e.sourceID = sourceID
	e.sinkIDs = sinkIDs
}

func (e *Engine) SetSinkTypes(types []string) {
	e.sinkTypes = types
}

func (e *Engine) SetDeadLetterSink(snk hermod.Sink) {
	e.deadLetterSink = snk
}

// IsDryRun reports whether this workflow is running as a preview: reading and
// processing normally, but writing to no sink and acknowledging nothing.
func (e *Engine) IsDryRun() bool {
	return e.config.DryRun
}

// currentSource returns the source the engine is reading from right now.
//
// The field is not stable for the engine's lifetime: DrainDLQ and the
// PrioritizeDLQ start-up path both replace it with a PrioritySource wrapper.
// Read it through here, never directly.
func (e *Engine) currentSource() hermod.Source {
	e.sourceMu.RLock()
	defer e.sourceMu.RUnlock()
	return e.source
}

// setSource replaces the source the engine reads from.
func (e *Engine) setSource(s hermod.Source) {
	e.sourceMu.Lock()
	e.source = s
	e.sourceMu.Unlock()
}

// GetSource returns the source configured for the engine.
func (e *Engine) GetSource() hermod.Source {
	return e.currentSource()
}

// GetSinks returns the sinks configured for the engine.
func (e *Engine) GetSinks() []hermod.Sink {
	return e.sinks
}

// DrainDLQ attempts to wrap the current source with a PrioritySource to drain DLQ messages.
func (e *Engine) DrainDLQ(ctx context.Context) error {
	if e.deadLetterSink == nil {
		return errors.New("no dead letter sink configured for this workflow")
	}

	dlqSource, ok := e.deadLetterSink.(hermod.Source)
	if !ok {
		return errors.New("dead letter sink does not support reading")
	}

	e.sourceMu.Lock()
	defer e.sourceMu.Unlock()

	// Check if already wrapped
	if _, ok := e.source.(*source.PrioritySource); ok {
		e.logger.Info("DLQ Drain requested: Source already prioritized", "workflow_id", e.workflowID)
		return nil
	}

	e.source = source.NewPrioritySource(dlqSource, e.source, e.logger)
	e.logger.Info("DLQ Drain initiated: PrioritySource active", "workflow_id", e.workflowID)
	return nil
}

func (e *Engine) setStatus(status string) {
	e.statusTracker.SetEngineStatus(status)
	e.notifyStatusChange()
}

func (e *Engine) setSourceStatus(status string) {
	e.statusTracker.SetSourceStatus(status)
	e.notifyStatusChange()
}

// setSourceStatusOnChange publishes the source status only when it differs
// from the current one. The read loop marks the source "running" before every
// read; publishing each time built and broadcast a full StatusUpdate per
// message. The periodic health check still publishes on its own tick.
func (e *Engine) setSourceStatusOnChange(status string) {
	if e.statusTracker.SetSourceStatusIfChanged(status) {
		e.notifyStatusChange()
	}
}

func (e *Engine) setSinkStatus(sinkID string, status string) {
	e.statusTracker.SetSinkStatus(sinkID, status)
	e.notifyStatusChange()
}

func (e *Engine) notifyStatusChange() {
	if e.onStatusChange != nil {
		e.onStatusChange(e.GetStatus())
	}
}

func (e *Engine) recordSourceActivity() {
	e.statusTracker.SetSourceStatus("running")
}

// LastMsgTime returns the time of the last message received from the source.
func (e *Engine) LastMsgTime() time.Time {
	_, _, _, lastMsgTime, _, _, _, _ := e.statusTracker.GetStatus()
	return lastMsgTime
}

// GetStatus returns the current status of the engine.
func (e *Engine) GetStatus() telemetry.StatusUpdate {
	sourceStatus, sinkStatuses, engineStatus, _, processed, dlq, latency, lag := e.statusTracker.GetStatus()

	update := telemetry.StatusUpdate{
		WorkflowID:      e.workflowID,
		EngineStatus:    engineStatus,
		SourceStatus:    sourceStatus,
		SourceID:        e.sourceID,
		SinkStatuses:    sinkStatuses,
		ProcessedCount:  processed,
		DeadLetterCount: dlq,
		AvgLatency:      latency,
		Lag:             lag,
		Throughput:      e.statusTracker.GetMPS(),
		ChangesMissing:  e.changesMissing.Load(),

		SinkCBStatuses: make(map[string]string),
		SinkBufferFill: make(map[string]float64)}
	for _, sw := range e.snapshotSinkWriters() {
		sw.cbMu.Lock()
		update.SinkCBStatuses[sw.sinkID] = sw.cbStatus
		sw.cbMu.Unlock()

		if fill, ok := sw.fill(cap(e.inFlightSem)); ok {
			update.SinkBufferFill[sw.sinkID] = fill
			// The fullest buffer, not the average: one jammed sink among
			// idle ones is the reading somebody needs to act on.
			update.Backpressure = max(update.Backpressure, fill)
		}
	}

	nodeMetrics := e.statusTracker.GetNodeMetrics()
	if len(nodeMetrics) > 0 {
		update.NodeMetrics = nodeMetrics
	}
	nodeErrorMetrics := e.statusTracker.GetNodeErrorMetrics()
	if len(nodeErrorMetrics) > 0 {
		update.NodeErrorMetrics = nodeErrorMetrics
	}
	update.ErrorRate = errorRate(processed, dlq, nodeErrorMetrics)
	nodeSamples := e.statusTracker.GetNodeSamples()
	if len(nodeSamples) > 0 {
		update.NodeSamples = nodeSamples
	}
	nodeLatencies := e.statusTracker.GetNodeLatencies()
	if len(nodeLatencies) > 0 {
		update.NodeLatencies = nodeLatencies
	}
	nodeBusy := e.statusTracker.GetNodeBusy()
	if len(nodeBusy) > 0 {
		update.NodeBusy = nodeBusy
	}
	nodeHeld := e.statusTracker.GetNodeHeld()
	if len(nodeHeld) > 0 {
		update.NodeHeld = nodeHeld
	}
	edgeMetrics := e.statusTracker.GetEdgeMetrics()
	if len(edgeMetrics) > 0 {
		update.EdgeMetrics = edgeMetrics
	}
	edgeCounts, sampledAt := e.statusTracker.SampleEdgeCounts()
	if len(edgeCounts) > 0 {
		update.EdgeCounts = edgeCounts
	}
	update.SampledAt = sampledAt
	update.Run = e.statusTracker.Runs().Snapshot()

	if e.dqScorer != nil {
		update.AverageDQScore = e.dqScorer.GetAverageScore(e.workflowID) * 100
	}

	return update
}

// errorRate is the share of messages that went wrong since the engine started.
//
// A message that fails in a node is never acknowledged, so it is not in
// processed and joins the total here. A message parked in the dead-letter sink
// is acknowledged, so it is already in processed and only counts as an error.
func errorRate(processed, deadLettered uint64, nodeErrors map[string]uint64) float64 {
	var failed uint64
	for _, n := range nodeErrors {
		failed += n
	}
	total := processed + failed
	if total == 0 {
		return 0
	}
	return min(1, float64(failed+deadLettered)/float64(total))
}

// Start begins the data transfer process.
func (e *Engine) Start(ctx context.Context) error {
	return e.runner.Start(ctx)
}

// HardStop attempts to forcefully and quickly stop the engine.
func (e *Engine) HardStop() {
	e.stopMu.Lock()
	if e.stopped {
		e.stopMu.Unlock()
		return
	}
	e.stopped = true
	e.stopMu.Unlock()

	if e.runner != nil && e.runner.cancel != nil {
		e.runner.cancel()
	}

	// Close components
	if e.buffer != nil {
		if closer, ok := e.buffer.(interface{ Close() error }); ok {
			_ = closer.Close()
		}
	}
	if src := e.currentSource(); src != nil {
		_ = src.Close()
	}
	for _, snk := range e.sinks {
		if snk != nil {
			_ = snk.Close()
		}
	}
}

func (e *Engine) SetSafeMode(enabled bool) {
	e.safeModeMu.Lock()
	defer e.safeModeMu.Unlock()
	e.safeMode = enabled
	if enabled {
		e.logger.Warn("Engine ENTERED SAFE MODE: all traffic diverted to DLQ", "workflow_id", e.workflowID)
	} else {
		e.logger.Info("Engine EXITED SAFE MODE", "workflow_id", e.workflowID)
	}
}

func (e *Engine) IsSafeMode() bool {
	e.safeModeMu.RLock()
	defer e.safeModeMu.RUnlock()
	return e.safeMode
}

func (e *Engine) DetectAnomaly(duration time.Duration) bool {
	avg := e.statusTracker.GetAvgLatency()
	if avg == 0 {
		return false
	}
	// Anomaly: 5x the average AND at least 500ms (to avoid noise on very fast pipelines)
	return duration > avg*5 && duration > 500*time.Millisecond
}

// AcquireNode attempts to acquire a concurrency slot for a specific node.
// This implements node-level backpressure.
func (e *Engine) AcquireNode(ctx context.Context, nodeID string) error {
	e.nodeSemsMu.RLock()
	sem, ok := e.nodeSems[nodeID]
	e.nodeSemsMu.RUnlock()

	if !ok {
		e.nodeSemsMu.Lock()
		if e.nodeSems == nil {
			e.nodeSems = make(map[string]chan struct{})
		}
		sem, ok = e.nodeSems[nodeID]
		if !ok {
			// Default node capacity from config or fallback
			limit := max(e.config.MaxInflight/2, 16)
			sem = make(chan struct{}, limit)
			e.nodeSems[nodeID] = sem
		}
		e.nodeSemsMu.Unlock()
	}

	select {
	case sem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// ReleaseNode releases a concurrency slot for a specific node.
func (e *Engine) ReleaseNode(nodeID string) {
	e.nodeSemsMu.RLock()
	sem, ok := e.nodeSems[nodeID]
	e.nodeSemsMu.RUnlock()
	if ok {
		select {
		case <-sem:
		default:
			// Should not happen if AcquireNode was called
		}
	}
}

func (e *Engine) Checkpoint(ctx context.Context) error {
	if e.checkpoint == nil {
		return nil
	}
	return e.checkpoint.Checkpoint(ctx)
}

func (e *Engine) GetConcurrency() int {
	return e.config.MaxInflight
}

func (e *Engine) UpdateConcurrency(n int) {
	if n < 1 {
		n = 1
	}
	e.config.MaxInflight = n
	e.logger.Info("Engine: concurrency updated", "workflow_id", e.workflowID, "new_concurrency", n)
}

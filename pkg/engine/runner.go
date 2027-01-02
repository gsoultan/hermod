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
	"fmt"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/guard"
	"github.com/gsoultan/hermod/pkg/comm/reply"
	"github.com/gsoultan/hermod/pkg/engine/config"
	"github.com/gsoultan/hermod/pkg/engine/idempotency"
	"github.com/gsoultan/hermod/pkg/engine/source"
	"github.com/gsoultan/hermod/pkg/engine/telemetry"
	"github.com/gsoultan/hermod/pkg/infra/tracing"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

type Runner struct {
	engine *Engine
	wg     sync.WaitGroup
	ctx    context.Context
	cancel context.CancelFunc
	errCh  chan error
	// lagState is only touched from the health-check path, which runs on a
	// single goroutine, so it needs no lock of its own.
	lagState lagState
	// slotLag is published by the health check and closed by the stop.
	slotLag slotLagGauge
}

func NewRunner(e *Engine) *Runner {
	return &Runner{
		engine: e,
		errCh:  make(chan error, 2),
	}
}

func (r *Runner) Start(ctx context.Context) (err error) {
	// The engine offers itself to the steps it runs, so a busy step is waited
	// out rather than failing the message (see Engine.WaitOutBusy).
	r.ctx, r.cancel = context.WithCancel(hermod.WithBusyWaiter(ctx, r.engine))
	// A pause on a failed message ends when the engine stops, whatever
	// context the paused write runs on (halt.go).
	r.engine.setHaltStop(r.ctx.Done())

	// Isolate the workflow: a panic in any synchronous part of the engine
	// (e.g. the source ingestion loop) must never crash the worker process or
	// affect other workflows. Recover here, convert the panic into an error,
	// and cancel the engine context so background goroutines unwind cleanly.
	defer func() {
		if rec := recover(); rec != nil {
			r.engine.logger.Error("Panic in engine runner",
				"workflow_id", r.engine.workflowID,
				"panic", rec,
				"stack", string(debug.Stack()))
			r.engine.setStatus(fmt.Sprintf("Error: panic: %v", rec))
			if r.cancel != nil {
				r.cancel()
			}
			err = fmt.Errorf("engine panic: %v", rec)
		}
	}()

	// Initialize Priority Source if enabled
	if r.engine.config.PrioritizeDLQ && r.engine.deadLetterSink != nil {
		if dlqSource, ok := r.engine.deadLetterSink.(hermod.Source); ok {
			r.engine.logger.Info("DLQ Priority enabled: wrapping source with PriorityMultiplexer", "workflow_id", r.engine.workflowID)
			r.engine.setSource(source.NewPrioritySource(dlqSource, r.engine.currentSource(), r.engine.logger))
		}
	}

	// Pre-flight checks: verify every sink is reachable before starting the
	// pipeline so we fail fast on a misconfigured/unreachable sink instead of
	// silently buffering messages that can never be delivered. Sources keep
	// their own runtime reconnect loop (see runSourceToBuffer), so they are not
	// part of this hard pre-flight.
	preflightStart := time.Now()
	if err := r.preflightSinks(r.ctx); err != nil {
		r.engine.setStatus("Error: " + err.Error())
		r.cancel()
		return err
	}
	if time.Since(preflightStart) > 5*time.Second {
		r.engine.logger.Warn("Sink pre-flight checks took longer than expected", "workflow_id", r.engine.workflowID, "duration", time.Since(preflightStart).Round(time.Millisecond))
	}

	// Initialize Sink Writers.
	var writersWg sync.WaitGroup
	r.engine.mu.RLock()
	numSinks := len(r.engine.sinks)
	sinkWriters := make([]*sinkWriter, numSinks)
	for i := range numSinks {
		snk := r.engine.sinks[i]
		sinkID := ""
		if i < len(r.engine.sinkIDs) {
			sinkID = r.engine.sinkIDs[i]
		}

		cfg := config.SinkConfig{}
		if i < len(r.engine.sinkConfigs) {
			cfg = r.engine.sinkConfigs[i]
		}
		r.engine.mu.RUnlock()

		bufferCap := cfg.BackpressureBuffer
		if bufferCap <= 0 {
			bufferCap = 1000
		}

		// A batch can only fill from messages that are in flight, so a batch
		// size above MaxInflight never completes on count and every flush waits
		// out BatchTimeout instead. Clamp to what is reachable and say so.
		if clamped := effectiveBatchSize(cfg.BatchSize, r.engine.config.MaxInflight); clamped != cfg.BatchSize {
			r.engine.logger.Warn("Sink batch_size exceeds engine max_inflight and was clamped; "+
				"raise max_inflight to use the configured batch size",
				"workflow_id", r.engine.workflowID,
				"sink_id", sinkID,
				"configured_batch_size", cfg.BatchSize,
				"max_inflight", r.engine.config.MaxInflight,
				"effective_batch_size", clamped)
			cfg.BatchSize = clamped
		}

		sw := &sinkWriter{
			engine: r.engine,
			sink:   snk,
			sinkID: sinkID,
			index:  i,
			config: cfg,
			ch:     make(chan *pendingMessage, bufferCap),
		}
		sw.currentBatchSize.Store(int64(cfg.BatchSize))
		// Initialize sharding if configured
		if cfg.ShardCount > 1 {
			sw.useShards = true
			sw.shardCount = cfg.ShardCount
			sw.shardKeyMeta = cfg.ShardKeyMeta
			sw.shards = make([]chan *pendingMessage, cfg.ShardCount)
			for si := 0; si < cfg.ShardCount; si++ {
				sw.shards[si] = make(chan *pendingMessage, bufferCap)
			}
		}
		// Eagerly initialize the spill-to-disk buffer (if configured) before any
		// producer or writer goroutine starts, so the producer path can read
		// sw.spillBuffer without a data race.
		sw.setupSpillBuffer()
		sinkWriters[i] = sw
		r.engine.mu.RLock()
	}
	r.engine.mu.RUnlock()
	r.engine.stopMu.Lock()
	r.engine.sinkWriters = sinkWriters
	r.engine.stopMu.Unlock()
	for _, sw := range sinkWriters {
		writersWg.Go(func() {
			sw.run(r.ctx)
		})
	}

	r.engine.logger.Info("Starting Hermod Engine", "workflow_id", r.engine.workflowID)
	r.engine.setStatus("connecting")
	telemetry.ActiveEngines.Inc()

	// Start Outbox Relay if enabled
	if r.engine.outboxStore != nil {
		r.wg.Go(func() {
			defer func() {
				if err := recover(); err != nil {
					r.engine.logger.Error("Panic in Outbox Relay", "error", err, "stack", string(debug.Stack()))
				}
			}()
			r.engine.runOutboxRelay(r.ctx)
		})
	}

	defer telemetry.ActiveEngines.Dec()

	// Status Checker
	r.wg.Go(func() {
		defer func() {
			if err := recover(); err != nil {
				r.engine.logger.Error("Panic in Status Checker", "error", err, "stack", string(debug.Stack()))
			}
		}()
		defer r.forgetSlotLag()
		interval := r.engine.config.StatusInterval
		if interval == 0 {
			interval = 1 * time.Second
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-r.ctx.Done():
				return
			case <-ticker.C:
				r.checkHealth(interval)
				r.engine.outcomes.flushDue(r.engine)
			}
		}
	})

	// Periodic Checkpointing
	if r.engine.config.CheckpointInterval > 0 {
		r.wg.Go(func() {
			defer func() {
				if err := recover(); err != nil {
					r.engine.logger.Error("Panic in Checkpointing", "error", err, "stack", string(debug.Stack()))
				}
			}()
			ticker := time.NewTicker(r.engine.config.CheckpointInterval)
			defer ticker.Stop()
			for {
				select {
				case <-r.ctx.Done():
					return
				case <-ticker.C:
					checkpointCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
					_ = r.engine.Checkpoint(checkpointCtx)
					cancel()
				}
			}
		})
	}

	// A wedged pipeline used to be indistinguishable from an idle one: the
	// workflow stayed active=true and "running", nothing was logged at any
	// level, and replication lag grew until someone restarted it by hand.
	r.wg.Go(func() {
		r.watchForStalls(r.ctx)
	})

	// The watchdog above only sees work the engine has already accepted. A
	// source that stops delivering entirely is invisible to it, so sources that
	// can vouch for their own stream are watched separately.
	r.wg.Go(func() {
		r.watchForStreamSilence(r.ctx)
	})

	// Main Loops: Ingestion and Processing
	var sinkWg sync.WaitGroup
	sinkWg.Go(func() {
		r.runBufferToSink(r.ctx, &sinkWg)
	})

	r.wg.Go(func() {
		// The source ingestion loop runs on its own goroutine, so the recover in
		// Start does not cover it. Without this, a panic anywhere in a source
		// connector — a nil dereference in a CDC parser, say — takes down the
		// whole worker process and every sibling workflow running on it.
		defer func() {
			if rec := recover(); rec != nil {
				r.failOnPanic("source ingestion", rec)
			}
		}()
		r.runSourceToBuffer(r.ctx)
	})

	// Wait for context to be done instead of blocking synchronously
	<-r.ctx.Done()
	// Not left to the health check: nothing waits for one that is under way,
	// and it can hang in the source.
	r.slotLag.close(r.engine.workflowID)

	// The source is closed only once the drain below is over (see
	// closeSourceOnShutdown), not here.
	sinkWg.Wait()
	// Wait for all in-flight per-message processing goroutines to finish before
	// closing the sink channels. Those goroutines (tracked by inFlightWg, not
	// sinkWg) are senders to sw.ch; closing the channel while they are still
	// sending would be a send-on-closed-channel race/panic.
	r.engine.inFlightWg.Wait()
	for _, sw := range r.engine.sinkWriters {
		if sw != nil {
			// Stop the spill-buffer consumer (which feeds back into sw.ch) and
			// wait for it to return before closing the channel, otherwise it can
			// send on a closed channel (race/panic). The source-to-buffer fan-out
			// has already finished (sinkWg.Wait above), so the spill consumer is
			// the only remaining sender to sw.ch.
			sw.shutdownSpill()
			if sw.useShards {
				for _, ch := range sw.shards {
					if ch != nil {
						close(ch)
					}
				}
			} else if sw.ch != nil {
				close(sw.ch)
			}
		}
	}

	// Drain sink writers
	if r.engine.config.DrainTimeout > 0 {
		done := make(chan struct{})
		go func() {
			writersWg.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(r.engine.config.DrainTimeout):
			// The budget has expired, and the writers' own detached write
			// contexts are cancelled at the same deadline, so they should be
			// unwinding now. Give them a grace period to finish and then stop
			// waiting: an unbounded <-done here meant one sink that never
			// returns held the whole process open, which is the failure mode
			// the timeout exists to escape.
			r.engine.logger.Warn("Sink writers draining exceeded drain_timeout",
				"workflow_id", r.engine.workflowID, "timeout", r.engine.config.DrainTimeout.String())
			select {
			case <-done:
			case <-time.After(drainAbandonGrace()):
				r.engine.logger.Error("Abandoning sink writer drain; a sink is not returning",
					"workflow_id", r.engine.workflowID, "grace", drainAbandonGrace().String())
			}
		}
	} else {
		writersWg.Wait()
	}
	// Every message the drain delivered has been acknowledged by now, so the
	// source can go. Closing it before the drain, as this did, refused those
	// acknowledgements: a RabbitMQ channel was already gone ("rabbitmq channel
	// not connected") and the broker redelivered them, and a Postgres source
	// had stopped reporting its position. Each message in flight at a stop was
	// delivered twice. Nothing in the drain waits on the source's Read, so a
	// source whose Read returns only on Close does not hold it up.
	r.closeSourceOnShutdown()
	r.closeSinksOnShutdown()
	close(r.errCh)

	// Final checkpoint
	if r.engine.checkpointHandler != nil {
		checkpointCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_ = r.engine.Checkpoint(checkpointCtx)
		cancel()
	}

	// Whatever the summary line counted since it last wrote, before the
	// engine says it has stopped.
	r.engine.outcomes.flush(r.engine)

	var lastErr error
	for err := range r.errCh {
		if err != nil {
			lastErr = err
		}
	}

	if lastErr != nil {
		r.engine.logger.Error("Hermod Engine stopped with error", "workflow_id", r.engine.workflowID, "error", lastErr)
		r.engine.setStatus("Error: " + lastErr.Error())
		return lastErr
	}

	r.engine.logger.Info("Hermod Engine stopped gracefully", "workflow_id", r.engine.workflowID)
	r.engine.setSourceStatus("")
	for _, id := range r.engine.sinkIDs {
		r.engine.setSinkStatus(id, "")
	}
	r.engine.setStatus("Stopped")
	return nil
}

// closeSourceOnShutdown closes the engine's source on the graceful shutdown
// path. This is critical for CDC sources (e.g. Postgres): their replication
// stream runs on an independent background context and is only torn down by
// Close(). Previously Close() was invoked solely from HardStop(), so a normal
// stop/restart (config change, lease handoff, worker shutdown) leaked the
// streaming goroutine and left the replication slot active. The next source
// instance would then contend with the leaked one for the same slot, so CDC
// silently stopped delivering data even though the worker appeared online.
// Close is safe to call here and is idempotent with HardStop.
func (r *Runner) closeSourceOnShutdown() {
	src := r.engine.currentSource()
	if src == nil {
		return
	}
	if err := src.Close(); err != nil {
		r.engine.logger.Warn("Error closing source during shutdown", "workflow_id", r.engine.workflowID, "error", err)
	}
}

func (r *Runner) closeSinksOnShutdown() {
	r.engine.mu.RLock()
	defer r.engine.mu.RUnlock()
	for _, snk := range r.engine.sinks {
		if snk == nil {
			continue
		}
		if err := snk.Close(); err != nil {
			r.engine.logger.Warn("Error closing sink during shutdown", "workflow_id", r.engine.workflowID, "error", err)
		}
	}
	if r.engine.deadLetterSink != nil {
		_ = r.engine.deadLetterSink.Close()
	}
}

func (r *Runner) checkHealth(interval time.Duration) {
	// A pass the stop overtakes sees every ping fail with "operation was
	// canceled". That is the stop, not an outage, so it reports nothing:
	// marking the workflow "reconnecting" and logging an error here made each
	// stop and restart read like a sink or source had gone down.
	stopping := func() bool { return r.ctx.Err() != nil }

	var err error
	if readyChecker, ok := r.engine.currentSource().(hermod.ReadyChecker); ok {
		err = readyChecker.IsReady(r.ctx)
	} else {
		err = r.engine.currentSource().Ping(r.ctx)
	}

	if err != nil && stopping() {
		return
	}
	if err != nil {
		r.forgetSlotLag()
		r.engine.logger.Error("Background source health check failed", "workflow_id", r.engine.workflowID, "error", err.Error())
		lastMsgTime := r.engine.statusTracker.GetLastMsgTime()
		recentActivity := !lastMsgTime.IsZero() && time.Since(lastMsgTime) < interval*2

		if !recentActivity {
			r.engine.setSourceStatus("reconnecting")
			r.engine.setStatus("reconnecting:source")
		}
	} else {
		r.engine.setSourceStatus("running")
		// Update lag if supported
		if lagReporter, ok := r.engine.currentSource().(hermod.LagReporter); ok {
			if lag, err := lagReporter.GetLag(r.ctx); err == nil {
				r.engine.statusTracker.SetLag(lag)
				r.publishSlotLag()

				// Retained WAL accumulates on the SOURCE database, so an
				// unnoticed stall fills someone else's primary rather than
				// degrading Hermod. Report the crossings.
				threshold := r.engine.config.LagWarnBytes
				if threshold == 0 {
					threshold = DefaultLagWarnBytes
				}
				breached, cleared := r.lagState.observe(lag, threshold)
				switch {
				case breached:
					r.engine.logger.Error("Source retention above threshold: the source database is holding WAL for this workflow",
						"workflow_id", r.engine.workflowID,
						"retained_bytes", lag,
						"threshold_bytes", threshold,
						"hint", "the pipeline is not acknowledging; check sink health and workflow status")
				case cleared:
					r.engine.logger.Info("Source retention back to normal",
						"workflow_id", r.engine.workflowID,
						"retained_bytes", lag)
				}
			} else {
				r.forgetSlotLag()
			}
		}
	}

	allSinksOk := true
	for i, snk := range r.engine.sinks {
		sinkID := ""
		if i < len(r.engine.sinkIDs) {
			sinkID = r.engine.sinkIDs[i]
		}
		if err := snk.Ping(r.ctx); err != nil {
			if stopping() {
				return
			}
			r.engine.logger.Error("Background sink health check failed", "workflow_id", r.engine.workflowID, "sink_id", sinkID, "error", err.Error())
			r.engine.setSinkStatus(sinkID, "reconnecting")
			if allSinksOk {
				r.engine.setStatus("reconnecting:sink:" + sinkID)
			}
			allSinksOk = false
		} else {
			// Up and answering, but a write is waiting for it to have room
			// (busy.go): that is what it shows until the write goes through.
			r.engine.setSinkStatus(sinkID, sinkStatusWhenUp(r.engine.busy.on(sinkID)))
		}
	}

	srcStatus, engStatus := r.engine.statusTracker.SourceAndEngineStatus()
	if allSinksOk && srcStatus == "running" {
		// Not while stalled. The stall watchdog owns that status: it sets it
		// when nothing completes while work is outstanding, and clears it again
		// when it sees progress resume (see watchForStalls).
		//
		// A wedged sink is not an unreachable one — it accepts connections and
		// answers Ping, it just never finishes a write. So allSinksOk stays
		// true here, and this used to overwrite "stalled" with "running" on the
		// next tick. The stall was real, the supervisor had already been told,
		// and the status the UI reads said the workflow was fine.
		//
		// The exclusion has to be applied by the write, not by an `if` around
		// it. engStatus above is a separate, earlier read: the watchdog sets
		// "stalled" in the gap often enough that CI saw it, and a guard testing
		// a stale value let the write through anyway.
		if engStatus != "running" && strings.HasPrefix(engStatus, "reconnecting") {
			r.engine.logger.Info("System reconnected successfully", "workflow_id", r.engine.workflowID, "action", "reconnect")
		}
		if r.engine.statusTracker.SetEngineStatusUnless("running", "stalled", StatusChangesMissing) {
			r.engine.notifyStatusChange()
		}
	}
}

// preflightAttempts is the number of times a sink is pinged during startup
// pre-flight before the engine gives up and fails to start.
const preflightAttempts = 3

// preflightSinks pings every configured sink (up to preflightAttempts times each
// with a short backoff) before the pipeline starts. It returns an error as soon
// as any sink remains unreachable, so a misconfigured sink fails the engine fast
// instead of silently accumulating undeliverable messages.
func (r *Runner) preflightSinks(ctx context.Context) error {
	r.engine.logger.Info("Runner: preflighting sinks", "count", len(r.engine.sinks))
	for i, snk := range r.engine.sinks {
		if snk == nil {
			continue
		}
		sinkID := ""
		if i < len(r.engine.sinkIDs) {
			sinkID = r.engine.sinkIDs[i]
		}
		if err := r.pingWithRetry(ctx, snk.Ping); err != nil {
			r.engine.logger.Error("Sink pre-flight check failed",
				"workflow_id", r.engine.workflowID,
				"sink_id", sinkID,
				"attempts", preflightAttempts,
				"error", err)
			return fmt.Errorf("sink pre-flight checks failed after %d attempts: %w", preflightAttempts, err)
		}
	}
	return nil
}

// pingWithRetry invokes ping up to preflightAttempts times, returning nil on the
// first success. Between attempts it waits a short, bounded backoff and honors
// context cancellation so it can never block startup indefinitely.
func (r *Runner) pingWithRetry(ctx context.Context, ping func(context.Context) error) error {
	const backoff = 50 * time.Millisecond
	var err error
	for attempt := range preflightAttempts {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(backoff):
			}
		}
		if err = ping(ctx); err == nil {
			return nil
		}
	}
	return err
}

// reconnectWait returns how long to wait before the next source reconnect
// attempt. It honors the configured SourceConfig.ReconnectIntervals (indexing by
// attempt and clamping to the last entry once exhausted) and only falls back to
// the supplied default interval when no reconnect intervals are configured.
func (r *Runner) reconnectWait(attempt int, fallback time.Duration) time.Duration {
	r.engine.mu.RLock()
	intervals := r.engine.sourceConfig.ReconnectIntervals
	r.engine.mu.RUnlock()
	if len(intervals) == 0 {
		return fallback
	}
	idx := attempt
	if idx >= len(intervals) {
		idx = len(intervals) - 1
	}
	return intervals[idx]
}

func (r *Runner) runSourceToBuffer(ctx context.Context) {
	reconnectAttempts := 0
	for {
		// Check source connection
		r.engine.mu.RLock()
		interval := r.engine.config.StatusInterval
		if interval == 0 {
			interval = 5 * time.Second
		}
		lastMsgTime := r.engine.statusTracker.GetLastMsgTime()
		needsPing := reconnectAttempts > 0 || lastMsgTime.IsZero() || time.Since(lastMsgTime) > interval
		r.engine.mu.RUnlock()

		if needsPing {
			var err error
			if readyChecker, ok := r.engine.currentSource().(hermod.ReadyChecker); ok {
				err = readyChecker.IsReady(ctx)
			} else {
				err = r.engine.currentSource().Ping(ctx)
			}

			if err != nil {
				if errors.Is(err, context.Canceled) {
					return
				}
				r.engine.setSourceStatus("reconnecting")
				if reconnectAttempts == 0 {
					r.engine.logger.Warn("Source disconnected, entering reconnect loop", "workflow_id", r.engine.workflowID, "error", err)
				}

				select {
				case <-ctx.Done():
					return
				case <-time.After(r.reconnectWait(reconnectAttempts, interval)):
					reconnectAttempts++
					continue
				}
			}
		}

		reconnectAttempts = 0
		r.engine.setSourceStatusOnChange("running")
		_, engStatus := r.engine.statusTracker.SourceAndEngineStatus()
		if engStatus == "reconnecting:source" || engStatus == "connecting" {
			if engStatus == "reconnecting:source" {
				r.engine.logger.Info("Source reconnected successfully", "workflow_id", r.engine.workflowID, "source_id", r.engine.sourceID, "action", "reconnect")
			}
			r.engine.setStatus("running")
		}

		select {
		case <-ctx.Done():
			return
		default:
			r.engine.checkpointMu.Lock()
			for r.engine.inCheckpoint {
				r.engine.checkpointMu.Unlock()
				time.Sleep(10 * time.Millisecond)
				r.engine.checkpointMu.Lock()
			}
			r.engine.checkpointMu.Unlock()

			m, err := r.engine.currentSource().Read(ctx)
			if err != nil {
				if errors.Is(err, context.Canceled) {
					return
				}
				if errors.Is(err, context.DeadlineExceeded) {
					continue
				}
				if guard.IsPanic(err) {
					r.failOnConnectorPanic(err)
					return
				}
				if r.reportGap(err) {
					select {
					case <-ctx.Done():
						return
					case <-time.After(r.reconnectWait(reconnectAttempts, interval)):
						reconnectAttempts++
					}
					continue
				}
				r.engine.logger.Error("Source read error", "workflow_id", r.engine.workflowID, "error", err)
				// A read failure means the source is (temporarily) unable to
				// deliver data. Surface it as a recoverable reconnect rather than
				// a silent error so the status reflects "reconnecting:source" and
				// the loop backs off before retrying instead of hot-spinning.
				r.engine.setSourceStatus("reconnecting")
				r.engine.setStatus("reconnecting:source")
				select {
				case <-ctx.Done():
					return
				case <-time.After(r.reconnectWait(reconnectAttempts, interval)):
					reconnectAttempts++
				}
				continue
			}

			if m == nil {
				continue
			}

			r.engine.recordSourceActivity()

			// The mark secret() answers for. It is set here, from the engine's
			// own configuration, and never from what the source delivered.
			if scoped, ok := m.(hermod.VHostScoped); ok && r.engine.vhost != "" {
				scoped.SetVHost(r.engine.vhost)
			}

			// Where a trace begins — but only if nothing upstream already
			// started one. The registry's multiplexer stamps a record as it
			// takes it from a sub-source; stamping again here would overwrite
			// that context and orphan the span it belongs to. When the engine
			// is used directly as a library there is nothing above it, and this
			// is the entry point.
			//
			// The span is started and ended around the handover rather than
			// around the Read above, because Read blocks until something
			// arrives — a quiet source would otherwise report minutes of
			// "reading" that were minutes of waiting.
			//
			// The context it produces cannot be passed on: the sink writers run
			// on other goroutines fed by the buffer, so it is stamped onto the
			// message instead and picked up again at the write.
			if !trace.SpanContextFromContext(tracing.Extract(ctx, m)).IsValid() {
				// Attributes deferred: tracing.Inject below depends on the
				// span context, not on them, so a non-recording span still
				// stamps the message exactly as before.
				readCtx, span := tracing.StartSpan(ctx, tracer, "source.receive")
				if span.IsRecording() {
					span.SetAttributes(
						attribute.String("workflow_id", r.engine.workflowID),
						attribute.String("message_id", m.ID()),
						attribute.String("table", m.Table()),
						attribute.String("operation", string(m.Operation())),
					)
				}
				tracing.Inject(readCtx, m)
				span.End()
			}

			if err := r.engine.buffer.Produce(ctx, m); err != nil {
				// On a stop the message was read and never buffered. It was not
				// acknowledged, so the source has it still: not an error.
				if ctx.Err() != nil {
					r.engine.logger.Info("Stopped before buffering a message read from the source; "+
						"it was not acknowledged", "workflow_id", r.engine.workflowID)
				} else {
					r.engine.logger.Error("Failed to write message to buffer", "workflow_id", r.engine.workflowID, "error", err)
				}
				m.Release()
			}
		}
	}
}

// failOnPanic ends the workflow over a panic recovered in one of its loops:
// it logs the panic with its stack, sets the status, hands Start the error and
// cancels the engine. It must be called from the deferred recover itself, so
// the stack it logs is the panicking one.
func (r *Runner) failOnPanic(loop string, rec any) {
	r.engine.logger.Error("Panic in "+loop+" loop",
		"workflow_id", r.engine.workflowID,
		"panic", rec,
		"stack", string(debug.Stack()))
	r.engine.setStatus(fmt.Sprintf("Error: panic: %v", rec))
	// Non-blocking: errCh is buffered and Start drains it after shutdown.
	// Sending before cancel keeps this ordered ahead of the close(r.errCh)
	// that follows ctx.Done().
	select {
	case r.errCh <- fmt.Errorf("%s panic: %v", loop, rec):
	default:
	}
	r.cancel()
}

// failOnConnectorPanic ends the workflow over a panic a connector recovered
// on its own goroutine and handed back as an error. Reconnecting would only
// meet the same record again, behind a "reconnecting" status that says
// nothing; failing hands the workflow to the registry, which logs why on the
// workflow and starts it again.
func (r *Runner) failOnConnectorPanic(err error) {
	r.engine.logger.Error("Panic in connector",
		"workflow_id", r.engine.workflowID,
		"error", err,
		"stack", guard.StackOf(err))
	r.engine.setStatus("Error: " + err.Error())
	select {
	case r.errCh <- err:
	default:
	}
	r.cancel()
}

func (r *Runner) runBufferToSink(ctx context.Context, sinkWg *sync.WaitGroup) {
	// A panic here used to be logged and dropped: the loop returned, nothing
	// drained the buffer again, and the workflow stayed "running" until the
	// stall watchdog noticed a minute later without knowing why.
	defer func() {
		if rec := recover(); rec != nil {
			r.failOnPanic("buffer-to-sink", rec)
		}
	}()
	if consumer, ok := r.engine.buffer.(hermod.Consumer); ok {
		numWorkers := cap(r.engine.inFlightSem)
		if numWorkers <= 0 {
			numWorkers = 128
		}

		// Two paths, because the two kinds of message want opposite things.
		//
		// A message with an ordering key has to go to the *same* worker every
		// time, or two changes to one row race and the later one can be written
		// first. It gets a private queue, and the order it was read in survives
		// to the sink.
		//
		// A message without one has no order to keep, and pinning it would only
		// cost throughput: a shared queue lets whichever worker is free take the
		// next message, which a fixed assignment cannot do — one slow message
		// would hold up everything behind it on that worker while others idle.
		// Measured, routing unkeyed traffic round-robin instead of sharing cost
		// ~40% (165k -> 97k msgs/s), so unkeyed traffic keeps the shared queue.
		//
		// The workers start as messages arrive (see messageWorkers): an engine
		// that never receives one holds none of them.
		workers := newMessageWorkers(numWorkers, r.wg.Go, func(m hermod.Message) {
			r.processMessage(ctx, m)
			// Slot released inside processMessage or by Done()
			r.engine.inFlightWg.Done()
			<-r.engine.inFlightSem
		})

		err := consumer.Consume(ctx, func(drainCtx context.Context, m hermod.Message) error {
			// Acquire inflight slot to maintain backpressure from buffer to workers
			select {
			case r.engine.inFlightSem <- struct{}{}:
			case <-drainCtx.Done():
				return drainCtx.Err()
			}

			queue := workers.queueFor(m)

			r.engine.inFlightWg.Add(1)
			select {
			case queue <- m:
				return nil
			case <-drainCtx.Done():
				r.engine.inFlightWg.Done()
				<-r.engine.inFlightSem
				return drainCtx.Err()
			}
		})
		workers.close()

		if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			r.engine.logger.Error("Buffer-to-Sink consumer error", "workflow_id", r.engine.workflowID, "error", err)
			r.errCh <- err
		}
	}
}

// bundle is every row one event produced for one sink. The first row is held
// apart so that the usual bundle, one row, needs no slice of its own.
type bundle struct {
	sinkIndex int
	first     hermod.Message
	more      []hermod.Message
}

// bundleTargets groups routed messages by sink, in the order the sinks were
// first reached, appending to out. Targets outside [0, writers) are dropped,
// as they always were. Targets are few, so a scan beats a map here: this runs
// once per event, and the caller passes a small array to append to so that an
// event reaching a few sinks allocates nothing for the grouping.
func bundleTargets(out []bundle, targets []RoutedMessage, writers int) []bundle {
	for _, t := range targets {
		if t.SinkIndex < 0 || t.SinkIndex >= writers || t.Message == nil {
			continue
		}
		placed := false
		for i := range out {
			if out[i].sinkIndex == t.SinkIndex {
				out[i].more = append(out[i].more, t.Message)
				placed = true
				break
			}
		}
		if !placed {
			out = append(out, bundle{sinkIndex: t.SinkIndex, first: t.Message})
		}
	}
	return out
}

// writeBundles hands each bundle to its sink's writer and waits for every
// outcome. It returns the first error reported, or nil when every write
// returned without one.
//
// One bundle — one sink, the common case — is written on this goroutine.
// Several are written concurrently, one goroutine each, so a slow sink does
// not hold up the others. Both wait for each write in the same way
// (writeBundle), so the only difference is where the wait runs.
func (r *Runner) writeBundles(ctx context.Context, bundles []bundle) error {
	switch len(bundles) {
	case 0:
		return nil
	case 1:
		return r.writeBundle(ctx, bundles[0])
	}
	var wg sync.WaitGroup
	errs := make(chan error, len(bundles))
	for _, b := range bundles {
		wg.Go(func() {
			if err := r.writeBundle(ctx, b); err != nil {
				errs <- err
			}
		})
	}
	wg.Wait()
	close(errs)
	return <-errs
}

// writeBundle queues one bundle on its sink's writer and waits for the
// writer's answer.
func (r *Runner) writeBundle(ctx context.Context, b bundle) error {
	sw := r.engine.sinkWriters[b.sinkIndex]
	pm := acquireBundle(b.first, b.more)
	defer releasePendingMessage(pm)
	sw.enqueueWithStrategy(ctx, pm, sw.snapshotConfig().BackpressureStrategy)
	select {
	case err := <-pm.done:
		return err
	case <-ctx.Done():
		// Shutdown. Abandoning the wait here reports a failure for a message
		// the writer is still draining and will deliver, so the
		// acknowledgement is skipped: the message goes out *and* replays on
		// the next start. Wait out the drain budget for a real answer instead
		// — the same budget the writer honours, so this cannot outlive it.
		drainCtx, cancelDrain := drainWriteContext(ctx, drainBudget(r.engine))
		defer cancelDrain()
		select {
		case err := <-pm.done:
			return err
		case <-drainCtx.Done():
			return drainCtx.Err()
		}
	}
}

// handledWithoutTarget reports whether a message that routed to no sink was
// handled all the same: written inline, parked where it failed, or dropped
// by a filter.
func handledWithoutTarget(m hermod.Message) bool {
	for _, k := range []string{MetaDeliveredInline, MetaDeadLettered, MetaFiltered} {
		if v, _ := hermod.MetadataValue(m, k); v == "true" {
			return true
		}
	}
	return false
}

// validateOrHold validates m against the workflow's schema. When the workflow
// pauses on a failure, a message that fails validation pauses it; a retry
// validates again, with the edited payload when there is one, and a skip
// returns the failure, marked, so it is parked.
func (r *Runner) validateOrHold(ctx context.Context, m hermod.Message) error {
	for attempt := 1; ; attempt++ {
		err := r.engine.validator.Validate(ctx, m.Data())
		if err == nil || !r.engine.PausesOnFailure() {
			return err
		}
		res, herr := r.engine.hold(ctx, Halt{NodeID: "validator", Error: err.Error(), Attempts: attempt}, m)
		if herr != nil {
			return herr
		}
		applyResolution(m, res)
		if res.Action == HaltSkip {
			return err
		}
	}
}

func (r *Runner) processMessage(ctx context.Context, m hermod.Message) {
	if m == nil {
		return
	}
	defer m.Release()

	defer func() {
		if p := recover(); p != nil {
			r.engine.logger.Error("Panic in message processing", "workflow_id", r.engine.workflowID, "panic", p, "stack", string(debug.Stack()))
		}
	}()

	// A caller may be waiting to hear what became of this message. It is told
	// once, on the way out, whichever way out that is — including a panic,
	// which leaves the outcome at what it starts as here.
	rs := replyState{
		out:    reply.Outcome{Status: reply.Failed, Error: "the workflow stopped before it finished with the message"},
		status: reply.Failed,
	}
	rs.id, rs.awaited = reply.Take(m)
	defer rs.resolve()
	defer r.runFinished(m, &rs)
	defer func() {
		if !rs.uncounted {
			r.engine.outcomes.note(r.engine, rs.status)
		}
	}()

	// Paused on a failed message: nothing new starts until that is answered.
	// A stop meanwhile leaves this one on the source, like any interrupted
	// message.
	if err := r.engine.waitWhilePaused(ctx); err != nil {
		rs.conclude(reply.Failed, err.Error(), m)
		rs.uncounted = true
		return
	}

	clock := r.engine.startClock()
	defer func() {
		duration := r.engine.processingTime(clock)
		telemetry.ProcessingLatency.WithLabelValues(r.engine.workflowID).Observe(duration.Seconds())
		r.engine.adaptiveThrottle(ctx, duration)
		if r.engine.DetectAnomaly(duration) {
			r.engine.logger.Warn("Anomaly detected in message processing", "workflow_id", r.engine.workflowID, "message_id", m.ID(), "duration", duration.String())
			m.SetMetadata("anomaly", "true")
			m.SetMetadata("anomaly_reason", "latency_spike")
		}
	}()

	// Ensure message has an idempotency key/ID set before routing to sinks
	if key, _ := idempotency.EnsureIdempotencyID(m); key == "" {
		telemetry.IdempotencyMissingTotal.WithLabelValues(r.engine.workflowID).Inc()
	}

	// Global workflow tracing
	if r.engine.traceRecorder != nil {
		r.engine.RecordTraceStep(ctx, m, "workflow_start", clock.start, nil, nil)
	}

	// Data validation
	if r.engine.validator != nil {
		vstart := time.Now()
		if err := r.validateOrHold(ctx, m); err != nil {
			if errors.Is(err, errHaltInterrupted) || ctx.Err() != nil {
				rs.conclude(reply.Failed, err.Error(), m)
				rs.uncounted = true
				return
			}
			r.engine.logger.Error("Message validation failed", "workflow_id", r.engine.workflowID, "message_id", m.ID(), "error", err)
			r.engine.UpdateNodeErrorMetric("validator", 1)
			r.engine.RecordTraceStep(ctx, m, "validator", vstart, nil, err)
			r.engine.ReportFailure(Failure{NodeID: "validator", Message: m, Err: err,
				DeadLettered: r.engine.deadLetterSink != nil && !r.engine.config.DryRun})
			rs.conclude(reply.Failed, err.Error(), m)

			// A message that fails validation fails it every time, so the only
			// two dispositions are "parked in the dead-letter queue" and "kept on
			// the source". Parking it and then not acknowledging is neither: the
			// source replays it forever, it can never pass, and every run parks
			// another copy — a queue that grows without bound behind a
			// replication slot that never advances. Acknowledge only what the
			// park actually preserved, the same rule the no-target branch below
			// already follows.
			// A dry run parks nothing and acknowledges nothing, so it takes
			// the same exit as having no dead-letter sink at all.
			if r.engine.deadLetterSink != nil && !r.engine.config.DryRun {
				m.SetMetadata("_hermod_validation_failed", "true")
				m.SetMetadata("_hermod_last_error", err.Error())
				if werr := r.engine.deadLetterSink.Write(ctx, m); werr != nil {
					r.engine.logger.Error("Dead-letter sink refused a message that failed validation; "+
						"leaving it unacknowledged so it is redelivered rather than lost",
						"workflow_id", r.engine.workflowID, "message_id", m.ID(), "error", werr)
					return
				}
				r.engine.recordDeadLetter("")
				r.engine.parked(m)
				rs.conclude(reply.DeadLettered, err.Error(), m)
				if outboxID, exists := hermod.MetadataValue(m, "_outbox_id"); exists && r.engine.outboxStore != nil {
					_ = r.engine.outboxStore.DeleteOutboxItem(ctx, outboxID)
				} else if aerr := r.engine.currentSource().Ack(ctx, m); aerr != nil {
					r.engine.logger.Error("Source acknowledgement failed after parking an invalid message",
						"workflow_id", r.engine.workflowID, "message_id", m.ID(), "error", aerr)
				}
			}
			return
		}
		r.engine.UpdateNodeMetric("validator", 1)
		r.engine.RecordTraceStep(ctx, m, "validator", vstart, nil, nil)
	}

	// Routing. Paused on a message no sink took, a retry routes it again.
	var targets []RoutedMessage
	for tries := 1; ; tries++ {
		if r.engine.router != nil {
			// Snapshot before routing, not after. For a node-graph workflow the
			// router runs the entire traversal, so by the time it returns every
			// node has already rewritten the message -- and the step is timestamped
			// here, ahead of all of them. Recording the message the router was
			// handed keeps the step's payload and its position in the trace
			// describing the same moment.
			var routed map[string]any
			if r.engine.WillTrace(m) {
				routed = m.ToMap()
			}
			rstart := time.Now()
			t, err := r.engine.router(ctx, m)
			if errors.Is(err, ErrWalkInterrupted) {
				// Expected on every stop with work in flight, and handled: the
				// message stays on the source. Not an error.
				r.engine.logger.Info("Message left unacknowledged by the stop", "workflow_id", r.engine.workflowID,
					"message_id", m.ID())
				r.engine.RecordTraceStepSnapshot(ctx, m, "router", rstart, nil, routed, err)
				rs.conclude(reply.Failed, err.Error(), m)
				rs.uncounted = true
				return
			}
			if err != nil {
				r.engine.logger.Error("Routing failed", "workflow_id", r.engine.workflowID, "message_id", m.ID(), "error", err)
				r.engine.RecordTraceStepSnapshot(ctx, m, "router", rstart, nil, routed, err)
				rs.conclude(reply.Failed, err.Error(), m)
				return
			}
			targets = t
			r.engine.RecordTraceStepSnapshot(ctx, m, "router", rstart, nil, routed, nil)
		} else {
			// Default: route to all sinks
			targets = make([]RoutedMessage, len(r.engine.sinks))
			for i := range r.engine.sinks {
				m.Retain()
				targets[i] = RoutedMessage{SinkIndex: i, Message: m}
			}
		}
		if len(targets) > 0 || !r.engine.PausesOnFailure() || !r.engine.hasSinks() || handledWithoutTarget(m) {
			break
		}
		res, herr := r.engine.hold(ctx, Halt{Error: errNoSinkReached, Attempts: tries}, m)
		if herr != nil {
			rs.conclude(reply.Failed, herr.Error(), m)
			rs.uncounted = true
			return
		}
		applyResolution(m, res)
		if res.Action == HaltSkip {
			break
		}
	}

	defer func() {
		for _, target := range targets {
			if target.Message != nil {
				target.Message.Release()
			}
		}
	}()

	if len(targets) == 0 {
		ack := func() {
			// A dry run acknowledges nothing: acknowledging is what advances a
			// replication slot or a polling watermark, and a preview that moves
			// the cursor consumes the data it was only meant to show.
			//
			// The processed count still advances. The message really did go
			// through the pipeline, and freezing the counter would have the
			// stall watchdog read a working dry run as a wedge.
			if r.engine.config.DryRun {
				r.engine.statusTracker.IncProcessed()
				return
			}
			// Even if filtered, we must acknowledge to prevent re-reading
			if outboxID, exists := hermod.MetadataValue(m, "_outbox_id"); exists && r.engine.outboxStore != nil {
				_ = r.engine.outboxStore.DeleteOutboxItem(ctx, outboxID)
			} else {
				_ = r.engine.currentSource().Ack(ctx, m)
			}
			r.engine.statusTracker.IncProcessed()
		}

		// A workflow with no sinks at all can never deliver anything, so there is
		// nothing to preserve: acknowledge and move on.
		if !r.engine.hasSinks() {
			ack()
			rs.conclude(reply.Completed, "", m)
			return
		}

		// A sink node configured to write inline delivers the message itself and
		// routes nothing, so it arrives here looking exactly like a message no
		// sink resolved for. It is the opposite: it is already written.
		// Acknowledging it is what lets a replication slot advance.
		if v, _ := hermod.MetadataValue(m, MetaDeliveredInline); m != nil && v == "true" {
			ack()
			rs.conclude(reply.Delivered, "", m)
			return
		}

		// A node that failed was already parked in the dead-letter sink where it
		// failed, and routes nothing afterwards — so it arrives here looking like
		// a message nothing handled. It is already preserved: acknowledging it is
		// correct, and parking it again just puts a second copy of one event in
		// the queue.
		if v, _ := hermod.MetadataValue(m, MetaDeadLettered); m != nil && v == "true" {
			ack()
			rs.conclude(reply.DeadLettered, lastError(m), m)
			return
		}

		// The workflow chose to deliver this message nowhere: a filter dropped
		// it. That is handled, not undeliverable. Without this it fell through
		// to the branch below with every message nothing could deliver, and
		// each record a filter dropped was parked in the dead-letter sink — or,
		// with none, never acknowledged.
		if v, _ := hermod.MetadataValue(m, MetaFiltered); m != nil && v == "true" {
			ack()
			rs.conclude(reply.Filtered, "", m)
			return
		}

		// The workflow HAS sinks and resolved none of them. This used to be
		// acknowledged and discarded exactly like a filtered message — the two
		// were indistinguishable — which during a sink outage acknowledged 1996
		// messages to the replication slot, advanced it past them, delivered
		// none, wrote none to a dead-letter queue and logged nothing. The data
		// was gone, and the "no data is lost, just restart it" behaviour seen
		// earlier only held while the slot happened not to have advanced yet.
		//
		// Undeliverable is not the same as unwanted, so it is no longer treated
		// as a successful delivery.
		telemetry.MessagesDroppedNoTarget.WithLabelValues(r.engine.workflowID).Inc()
		r.engine.reportUnroutable(m)
		rs.conclude(reply.Failed, errNoSinkReached, m)

		// Preferred: park it in the dead-letter sink, which preserves the message
		// and lets the source advance — but only if the park actually worked.
		// This used to acknowledge unconditionally, so a dead-letter sink that
		// was unreachable turned every undeliverable message into a silent drop:
		// the one outcome the sink exists to prevent, and the exact opposite of
		// what the branch below does when there is no sink at all.
		if r.engine.deadLetterSink != nil {
			if err := r.engine.writeToDLQ(ctx, "", m); err == nil {
				ack()
				rs.conclude(reply.DeadLettered, errNoSinkReached, m)
				return
			}
			// The park failed, so the message is nowhere. That is the same
			// position as having no dead-letter sink, and it gets the same
			// answer: fall through and do not acknowledge.
			r.engine.logger.Error("Dead-letter sink refused an undeliverable message; "+
				"leaving it unacknowledged so it is redelivered rather than lost",
				"workflow_id", r.engine.workflowID, "message_id", m.ID())
		}

		// No dead-letter sink: do NOT acknowledge. Leaving the message
		// un-acknowledged keeps it on the source — for a replication slot that
		// means the WAL is retained and replays on the next run — which is the
		// same choice the routing-error path above already makes. Retention is
		// visible (the lag threshold reports it) and recoverable; a silent drop
		// is neither.
		return
	}

	// The rows this event produced for one sink go to that sink's writer as
	// one bundle, so they land in one batch however the writer cuts it. Two
	// branches each building a row for a group that commits together is the
	// case that needs it: queued one by one, the writer could commit one row
	// and then the other, and the group would have kept its promise to neither.
	var bundleBuf [4]bundle
	if err := r.writeBundles(ctx, bundleTargets(bundleBuf[:0], targets, len(r.engine.sinkWriters))); err != nil {
		// A dry run skipped the write deliberately. Returning here is still
		// correct — it is what keeps the acknowledgement below from running,
		// and a message nothing wrote must not advance the source — but it is
		// not an error and must not be reported as one, and the message did
		// pass through the pipeline, so it still counts as processed.
		if isDryRunSkip(err) {
			telemetry.MessagesProcessed.WithLabelValues(r.engine.workflowID, r.engine.sourceID).Inc()
			r.engine.statusTracker.IncProcessed()
			rs.conclude(reply.Completed, "", firstRouted(targets, m))
			return
		}
		r.engine.logger.Error("Sink write error", "workflow_id", r.engine.workflowID, "error", err)
		rs.conclude(reply.Failed, err.Error(), firstRouted(targets, m))
		return
	}

	// Every write returned without an error. That is not the same as every
	// write having reached its sink: a write that failed and was parked in the
	// dead-letter sink also returns none, so that the source is acknowledged.
	// The caller is told which of the two happened.
	r.engine.delivered(targets)
	if parked := firstDeadLettered(targets); parked != nil {
		rs.conclude(reply.DeadLettered, lastError(parked), parked)
	} else {
		rs.conclude(reply.Delivered, "", firstRouted(targets, m))
	}

	// Acknowledge the message to the source after all successful sink writes.
	//
	// For a CDC source this is what advances the replication slot, and it is a
	// network round trip to the upstream server. On the engine's own context it
	// is refused the moment shutdown begins, so every message the drain
	// successfully delivered would be replayed on the next start — a duplicate
	// per in-flight message per deploy. It gets the same detached, bounded
	// treatment as the write it confirms.
	ackCtx := ctx
	if ctx.Err() != nil {
		var cancelAck context.CancelFunc
		ackCtx, cancelAck = drainWriteContext(ctx, drainBudget(r.engine))
		defer cancelAck()
	}
	if outboxID, exists := hermod.MetadataValue(m, "_outbox_id"); exists && r.engine.outboxStore != nil {
		if err := r.engine.outboxStore.DeleteOutboxItem(ackCtx, outboxID); err != nil {
			r.engine.logger.Error("Failed to delete outbox item", "workflow_id", r.engine.workflowID, "id", outboxID, "error", err)
		}
	} else if err := r.engine.currentSource().Ack(ackCtx, m); err != nil {
		r.engine.logger.Error("Source acknowledgement failed", "workflow_id", r.engine.workflowID, "error", err)
		return
	}

	telemetry.MessagesProcessed.WithLabelValues(r.engine.workflowID, r.engine.sourceID).Inc()
	r.engine.statusTracker.IncProcessed()
}

// drainAbandonGrace is how long shutdown waits for sink writers *after* the
// drain budget has already expired. The writers' write contexts are cancelled
// at the budget, so this only covers unwinding; a sink that still has not
// returned is not going to, and holding the process open for it turns a slow
// destination into a stuck deploy. Derived from the shared budget so it cannot
// push the total past the orchestrator's grace period.
func drainAbandonGrace() time.Duration { return config.Shutdown().Grace }

// keyedQueueDepth is how many messages one worker's private queue holds.
//
// It only has to cover the gap between the producer handing over a message and
// the worker picking it up; anything deeper just moves the queue, because the
// inflight semaphore already bounds total work in flight. Small keeps a hot row
// from hoarding buffer that other rows need.
const keyedQueueDepth = 8

// keyedWorkerFor returns the worker that owns a message's ordering key, or -1
// when the message has none and any worker will do.
//
// Hashing the key is what makes the order survive: every change to one row lands
// on one worker and is processed in the order it was read. The key must identify
// the row rather than the change — a CDC message's ID is its LSN, unique per
// change, so hashing that would scatter a row across every worker and guarantee
// exactly the reordering this exists to prevent.
func keyedWorkerFor(m hermod.Message, numWorkers int) int {
	key := hermod.OrderingKey(m)
	if key == "" {
		return -1
	}
	if numWorkers <= 1 {
		return 0
	}
	// FNV-1a inline: this runs once per message, and the hash is four lines.
	// Going through a sync.Pool for it costs a Get/Put round trip and an
	// interface assertion to save nothing — there is no allocation to avoid.
	const (
		offset32 = 2166136261
		prime32  = 16777619
	)
	sum := uint32(offset32)
	for i := range len(key) {
		sum ^= uint32(key[i])
		sum *= prime32
	}
	return int(sum % uint32(numWorkers))
}

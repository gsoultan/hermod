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
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"hash/fnv"
	"math/rand"
	"runtime/debug"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/buffer"
	"github.com/gsoultan/hermod/pkg/engine/config"
	"github.com/gsoultan/hermod/pkg/engine/telemetry"
	"github.com/gsoultan/hermod/pkg/infra/tracing"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

type sinkWriter struct {
	engine *Engine
	sink   hermod.Sink
	sinkID string
	index  int
	config config.SinkConfig

	ch chan *pendingMessage
	// Optional sharding for per-key ordering with parallelism
	useShards    bool
	shardCount   int
	shardKeyMeta string
	shards       []chan *pendingMessage
	shardWg      sync.WaitGroup

	// Spill to Disk
	spillBuffer hermod.Producer
	// spillCancel stops the spill-buffer consumer goroutine, and spillWg waits
	// for it to fully return. The consumer feeds messages back into w.ch, so it
	// must be stopped before w.ch is closed to avoid a send-on-closed-channel
	// race/panic during shutdown.
	spillCancel context.CancelFunc
	spillWg     sync.WaitGroup

	// Circuit Breaker state
	cbMu          sync.RWMutex
	cbFailCount   int
	cbLastFailure time.Time
	cbOpenUntil   time.Time
	cbStatus      string // "closed", "open", "half-open"

	// Adaptive Batching. currentBatchSize is exported observability state that
	// may be read concurrently (status snapshots, tests) while a writer goroutine
	// adjusts it, so it is an atomic. The actual hot-loop batch sizing uses a
	// goroutine-local copy (see runOn) to keep sharded writers race-free.
	currentBatchSize atomic.Int64
	// held is how many messages this writer has taken off its channel into a
	// batch that is being built or written. They have left the channel but
	// still hold their in-flight slots, so a sink's fill counts them; see
	// Engine.GetStatus.
	held         atomic.Int64
	batchTimeout time.Duration
	updateMu     sync.RWMutex
}

type pendingMessage struct {
	msg hermod.Message
	// more holds the rest of a bundle: the other rows one event produced for
	// this sink. They travel with msg, land in the same batch, and answer on
	// the same done channel, so a sink that commits together sees the whole
	// event at once and the event succeeds or fails as one.
	more     []hermod.Message
	done     chan error
	refCount atomic.Int32
}

var pendingMessagePool = sync.Pool{
	New: func() any {
		return &pendingMessage{
			done:     make(chan error, 1),
			refCount: atomic.Int32{},
		}
	},
}

func acquirePendingMessage(msg hermod.Message) *pendingMessage {
	pm := pendingMessagePool.Get().(*pendingMessage)
	pm.msg = msg
	pm.refCount.Store(2) // One for the producer/runner, one for the writer/backpressure
	return pm
}

// acquireBundle is acquirePendingMessage for every row one event produced for
// one sink. The rows are retained here and released with the bundle.
func acquireBundle(first hermod.Message, more []hermod.Message) *pendingMessage {
	first.Retain()
	for _, m := range more {
		m.Retain()
	}
	pm := acquirePendingMessage(first)
	pm.more = append(pm.more[:0], more...)
	return pm
}

// pendingOverReleases counts releases that arrived after a pendingMessage was
// already fully released. It is always a caller bug — the count should stay at
// zero — but it is survivable, so it is recorded rather than fatal. Exposed for
// tests and diagnostics.
var pendingOverReleases atomic.Int64

// PendingOverReleaseCount reports how many times a pendingMessage was released
// more often than it was referenced. Any non-zero value indicates unbalanced
// release bookkeeping somewhere in the writer paths.
func PendingOverReleaseCount() int64 { return pendingOverReleases.Load() }

// signalDone reports a message's outcome without ever blocking.
//
// done has capacity 1 and only the first outcome is meaningful, but several
// sites can conclude the same message — the sink writer finishing it and the
// drop_oldest evictor discarding it, for instance. A raw send from the second
// one blocks forever on a channel nobody will read again, and a blocked writer
// goroutine stops draining its channel, backs up the ingestion buffer, blocks
// the source's dispatch and stops replication acknowledgement. Dropping the
// redundant outcome is correct and cannot wedge anything.
func signalDone(pm *pendingMessage, err error) {
	if pm == nil {
		return
	}
	select {
	case pm.done <- err:
	default:
	}
}

func releasePendingMessage(pm *pendingMessage) {
	// A pendingMessage is shared between a producer (the runner) and a consumer
	// (the sinkWriter or backpressure strategy). It must only be returned to the
	// pool when BOTH have finished their work — and exactly once.
	//
	// This guarded the Put with `refCount.Add(-1) > 0`, which returns early only
	// for a POSITIVE remainder. With 14 release sites against 2 acquire sites, a
	// third release drove the count to -1 — not > 0 — and fell through to Put the
	// object into the pool a second time. Two subsequent Gets then handed one
	// *pendingMessage to two goroutines, which raced on pm.msg (acquire writes
	// it, enqueueWithStrategy reads it) and shared a single done channel of
	// capacity 1, so one owner consumed the other's completion signal and that
	// message was never confirmed.
	//
	// Only the release that observes the exact 1 -> 0 transition may tear down,
	// and the count is never allowed below zero.
	for {
		n := pm.refCount.Load()
		if n <= 0 {
			// Already fully released. An extra release is a no-op, never a
			// second Put.
			pendingOverReleases.Add(1)
			return
		}
		if !pm.refCount.CompareAndSwap(n, n-1) {
			continue // lost the race, re-read and retry
		}
		if n-1 > 0 {
			return // other references outstanding
		}
		break // this call owns the teardown
	}

	if pm.msg != nil {
		pm.msg.Release()
		pm.msg = nil
	}
	for i, m := range pm.more {
		m.Release()
		pm.more[i] = nil
	}
	pm.more = pm.more[:0]

	// Reset the done channel by reading if it has anything (should be empty though)
	select {
	case <-pm.done:
	default:
	}
	pendingMessagePool.Put(pm)
}

var fnvPool = sync.Pool{
	New: func() any {
		return fnv.New32a()
	},
}

// errDryRun reports that a write was skipped because the workflow is in
// dry-run mode. It is deliberately not a failure — the sink was never called,
// so there is nothing to retry, nothing to dead-letter and no evidence about
// the sink's health — but it is not a delivery either, so the caller must not
// acknowledge the message to the source.
var errDryRun = errors.New("dry-run: message not written")

// isDryRunSkip reports whether err is the dry-run sentinel. The sentinel
// never leaves this package — every method that can return it is unexported —
// so this stays unexported with it.
func isDryRunSkip(err error) bool { return errors.Is(err, errDryRun) }

func (e *Engine) prepareDLQMessage(m hermod.Message, sinkID string, errStr string) {
	if m == nil {
		return
	}
	if sinkID != "" {
		m.SetMetadata("_hermod_failed_sink", sinkID)
	}
	if errStr != "" {
		m.SetMetadata("_hermod_last_error", errStr)
	}
	m.SetMetadata("_hermod_failed_at", time.Now().Format(time.RFC3339))
	e.recordDeadLetter(sinkID)
}

// recordDeadLetter counts one parked message and reports the alert threshold
// the moment it is crossed.
//
// Every path that parks a message has to come through here. Dead-lettering
// changes no status by itself, so the registry's OnStatusChange callback —
// where the threshold alert lives — was never invoked by the very thing it
// watches: a workflow parking every message it received kept reporting
// "running" and never alerted.
func (e *Engine) recordDeadLetter(sinkID string) {
	count := e.statusTracker.IncDeadLetter()
	telemetry.DeadLetterCount.WithLabelValues(e.workflowID, sinkID).Inc()

	// The crossing, once. Firing for every message past the line would have
	// the registry write workflow, source and sink status rows to storage per
	// dead-lettered message, which turns an alert into an outage.
	if t := e.config.DLQThreshold; t > 0 && count == uint64(t) {
		e.notifyStatusChange()
	}
}

// DeadLetter is one message the dead-letter sink accepted, as the observer set
// with SetDeadLetterObserver hears it.
type DeadLetter struct {
	WorkflowID string
	MessageID  string
	// NodeID is the workflow node that rejected the message, when a node did.
	NodeID string
	// SinkID is the sink that refused it, when a sink did. Both are empty for
	// a message that failed validation or reached no sink at all.
	SinkID   string
	Error    string
	FailedAt time.Time
	// Message is the parked message. It is valid only for the duration of the
	// callback: the engine releases it afterwards, so copy what you keep.
	Message hermod.Message
}

// DeadLetterObserver is called, synchronously, after each successful park. It
// runs on the write path, so it must not block.
type DeadLetterObserver func(DeadLetter)

// SetDeadLetterObserver registers fn to hear every message the dead-letter
// sink accepts. A park that failed is not reported: nothing was kept, and the
// message stays on the source instead.
func (e *Engine) SetDeadLetterObserver(fn DeadLetterObserver) {
	e.onDeadLetter = fn
}

// DeliveredObserver is called, synchronously, for each sink a message was
// delivered to, with the message as that sink received it. It runs on the
// processing path, so it must not block, and the message is valid only for
// the duration of the call.
type DeliveredObserver func(sinkID string, m hermod.Message)

// SetDeliveredObserver registers fn to hear every delivery. A write that
// failed and was parked is not one: the dead letter observer hears that.
func (e *Engine) SetDeliveredObserver(fn DeliveredObserver) {
	e.onDelivered = fn
}

// delivered tells the observer which sinks took a message. Every write
// returned without an error by now, so a target is either delivered or was
// parked, and a parked one carries _hermod_failed_at.
func (e *Engine) delivered(targets []RoutedMessage) {
	if e.onDelivered == nil {
		return
	}
	for _, t := range targets {
		if t.Message == nil || t.SinkIndex < 0 || t.SinkIndex >= len(e.sinkWriters) {
			continue
		}
		if v, _ := hermod.MetadataValue(t.Message, "_hermod_failed_at"); v != "" {
			continue
		}
		e.onDelivered(e.sinkWriters[t.SinkIndex].sinkID, t.Message)
	}
}

// parked tells the observer about a message the dead-letter sink just took.
// What it reports comes from the metadata prepareDLQMessage and the callers
// put on the message, so it says what the parked copy says.
func (e *Engine) parked(m hermod.Message) {
	if e.onDeadLetter == nil || m == nil {
		return
	}
	meta := m.Metadata()
	failedAt, err := time.Parse(time.RFC3339, meta["_hermod_failed_at"])
	if err != nil {
		failedAt = time.Now()
	}
	e.onDeadLetter(DeadLetter{
		WorkflowID: e.workflowID,
		MessageID:  m.ID(),
		NodeID:     meta["_hermod_failed_node"],
		SinkID:     meta["_hermod_failed_sink"],
		Error:      meta["_hermod_last_error"],
		FailedAt:   failedAt,
		Message:    m,
	})
}

// DeadLetterNodeFailure sends a message that a workflow node could not process
// to the dead-letter sink, and reports whether it went anywhere.
//
// Node failures did not reach the dead-letter sink at all. The traversal logged
// "Node %s failed" and released the message, so a workflow with a dead-letter
// sink configured still lost every message a transformation, condition or any
// other node rejected — the DLQ covered validation and sink failures only, and
// the gap was invisible because the log line looked like handling.
//
// Returning false means nothing was configured to catch it, which is the
// caller's cue to say so rather than imply the message was kept.
func (e *Engine) DeadLetterNodeFailure(ctx context.Context, nodeID string, msg hermod.Message, cause error) bool {
	if e.deadLetterSink == nil || msg == nil {
		return false
	}

	// A dry run writes nowhere, so nothing was preserved. Reporting false is
	// what stops the caller acknowledging a message it did not park — the
	// message stays on the source and comes back on the next read.
	if e.config.DryRun {
		e.logger.Info("[DRY-RUN] Node failure would be dead-lettered",
			"workflow_id", e.workflowID, "node_id", nodeID, "message_id", msg.ID())
		return false
	}

	return e.deadLetterNodeFailure(ctx, nodeID, msg, cause)
}

// DeadLetterOrphanedMessage parks a failed message that has no source left
// holding it, and reports whether that worked.
//
// It ignores dry-run, which every other write path honours. The reason the
// others can decline is that declining preserves the message: nothing is
// acknowledged, so it stays on the source and the next run sees it again. A
// resumed message has no source — the suspended row is deleted as soon as the
// resume returns — so declining here would not preserve it, it would destroy
// it. Losing data is the one outcome dry-run exists to prevent, so this is the
// one place a dry run writes.
func (e *Engine) DeadLetterOrphanedMessage(ctx context.Context, nodeID string, msg hermod.Message, cause error) bool {
	if e.deadLetterSink == nil || msg == nil {
		return false
	}
	if e.config.DryRun {
		e.logger.Warn("[DRY-RUN] Parking a resumed message in the dead-letter sink: it has no "+
			"source to return to, so declining the write would lose it",
			"workflow_id", e.workflowID, "node_id", nodeID, "message_id", msg.ID())
	}
	return e.deadLetterNodeFailure(ctx, nodeID, msg, cause)
}

func (e *Engine) deadLetterNodeFailure(ctx context.Context, nodeID string, msg hermod.Message, cause error) bool {
	errStr := ""
	if cause != nil {
		errStr = cause.Error()
	}
	e.prepareDLQMessage(msg, "", errStr)
	if nodeID != "" {
		msg.SetMetadata("_hermod_failed_node", nodeID)
	}
	keepDiagnosis(msg, cause)

	if err := e.deadLetterSink.Write(ctx, msg); err != nil {
		e.logger.Error("Dead-letter write failed for a node failure; the message is lost",
			"workflow_id", e.workflowID, "node_id", nodeID, "message_id", msg.ID(), "error", err)
		return false
	}
	// The message is preserved. Say so on the message itself, so the engine's
	// no-target branch acknowledges it rather than parking a second copy.
	msg.SetMetadata(MetaDeadLettered, "true")
	e.parked(msg)
	return true
}

// keepDiagnosis puts the diagnosis cause carries on msg, so the dead letters
// page can lay it out. A failure without one keeps none.
func keepDiagnosis(msg hermod.Message, cause error) {
	d := hermod.DiagnosisOf(cause)
	if d == nil {
		return
	}
	if b, err := json.Marshal(d); err == nil {
		msg.SetMetadata(hermod.DiagnosisMetadataKey, string(b))
	}
}

// writeToDLQ parks messages in the dead-letter sink and reports whether that
// worked.
//
// It used to return nothing. Every caller therefore followed it with `return
// nil` — telling the engine the message was delivered — and one of them said so
// in a comment: "Message preserved in DLQ". That was a claim, not a check. When
// the dead-letter sink was unreachable the failure was logged, a metric was
// incremented, and the message was acknowledged and lost, which is precisely
// what a dead-letter sink exists to prevent.
//
// The engine already holds the opposite position a few lines away, in the
// branch for a workflow with no dead-letter sink at all: it deliberately does
// not acknowledge, because "retention is visible and recoverable; a silent drop
// is neither". A DLQ write that failed leaves the message in exactly that
// position — nowhere — so it now gets exactly that treatment.
func (e *Engine) writeToDLQ(ctx context.Context, sinkID string, msgs ...hermod.Message) error {
	if e.deadLetterSink == nil || len(msgs) == 0 {
		return nil
	}

	// The dead-letter sink is a real destination like any other, so a dry run
	// must not write to it. Returning the sentinel rather than nil matters:
	// the engine's no-target branch acknowledges only when a park succeeded,
	// and nothing was parked here.
	if e.config.DryRun {
		e.logger.Info("[DRY-RUN] Message would be written to the dead-letter sink",
			"workflow_id", e.workflowID, "sink_id", sinkID, "count", len(msgs))
		return errDryRun
	}

	// If the DLQ sink supports batching, use it
	if bsnk, ok := e.deadLetterSink.(hermod.BatchSink); ok && len(msgs) > 1 {
		for _, m := range msgs {
			e.prepareDLQMessage(m, sinkID, "")
		}
		if err := bsnk.WriteBatch(ctx, msgs); err != nil {
			e.logger.Error("Failed to write batch to Dead Letter Sink", "workflow_id", e.workflowID, "error", err)
			telemetry.DeadLetterErrors.WithLabelValues(e.workflowID, sinkID).Inc()
			return fmt.Errorf("dead-letter sink write failed: %w", err)
		}
		for _, m := range msgs {
			m.SetMetadata(MetaDeadLettered, "true")
			e.parked(m)
		}
		return nil
	}

	// Fallback to single writes. The first failure is returned rather than
	// collected: the caller's only decision is whether the batch is safe to
	// acknowledge, and one message that did not land makes it unsafe.
	var firstErr error
	for _, m := range msgs {
		e.prepareDLQMessage(m, sinkID, "")
		if err := e.deadLetterSink.Write(ctx, m); err != nil {
			e.logger.Error("Failed to write to Dead Letter Sink", "workflow_id", e.workflowID, "error", err)
			telemetry.DeadLetterErrors.WithLabelValues(e.workflowID, sinkID).Inc()
			if firstErr == nil {
				firstErr = fmt.Errorf("dead-letter sink write failed: %w", err)
			}
			continue
		}
		// Parked. Marked after the write, so the copy in the dead-letter sink
		// does not carry it, and the caller of a waiting request can be told
		// its message was parked rather than delivered.
		m.SetMetadata(MetaDeadLettered, "true")
		e.parked(m)
	}
	return firstErr
}

// retryDelay is how long to wait after failed attempt j (0-based) to sink i:
// the sink's own schedule when it has one, else a linear backoff on base, with
// ±20% jitter so writers that failed together do not retry together.
func (e *Engine) retryDelay(i, j int, base time.Duration) time.Duration {
	var interval time.Duration
	if i >= 0 && i < len(e.sinkConfigs) && len(e.sinkConfigs[i].RetryIntervals) > 0 {
		if j < len(e.sinkConfigs[i].RetryIntervals) {
			interval = e.sinkConfigs[i].RetryIntervals[j]
		} else {
			interval = e.sinkConfigs[i].RetryIntervals[len(e.sinkConfigs[i].RetryIntervals)-1]
		}
	} else {
		interval = time.Duration(j+1) * base
	}
	jitter := 0.8 + rand.Float64()*0.4 //nolint:gosec // G404: jitter only spreads retries out; nothing relies on it being unpredictable.
	return time.Duration(float64(interval) * jitter)
}

// writeToSink writes a single message to the sink with retry/reconnect.
// Optional onAttemptError observers are invoked on every individual sink write
// failure (including transient failures that a later retry recovers from). This
// lets callers (e.g. the circuit breaker) account for the underlying sink
// health even when retries ultimately succeed.
func (e *Engine) writeToSink(ctx context.Context, snk hermod.Sink, msg hermod.Message, sinkID string, i int, onAttemptError ...func()) error {
	if msg == nil {
		return nil
	}
	// Continue the trace the source read started. This runs on a different
	// goroutine from the read, so the link comes off the message rather than
	// out of ctx; without it every write is the root of its own trace.
	ctx = tracing.Extract(ctx, msg)

	// Trace single write.
	//
	// The attributes are set after the span rather than passed to Start, so
	// they are not built for a span nobody records — which, with no
	// TracerProvider installed, is every span. Building them eagerly cost
	// three attribute values, a slice and the option wrapper per message.
	//
	// This is equivalent only because the sampler does not read attributes:
	// internal/observability builds the provider with WithBatcher and
	// WithResource alone, so it gets the default ParentBased(AlwaysSample).
	// An attribute-consulting sampler would need them back on Start —
	// TestSinkWriteSpanStillCarriesItsAttributes is what would catch that.
	var span trace.Span
	ctx, span = tracing.StartSpan(ctx, tracer, "sink.write")
	if span.IsRecording() {
		span.SetAttributes(
			attribute.String("workflow_id", e.workflowID),
			attribute.String("sink_id", sinkID),
			attribute.String("message_id", msg.ID()),
		)
	}
	defer span.End()

	// Dry-run is checked before every other branch in this function. It used to
	// sit below the safe-mode and failed-validation diverts, both of which write
	// to the dead-letter sink, so a "dry" run performed real writes against a
	// real destination. A dry run writes nowhere, the DLQ included.
	if e.config.DryRun {
		e.logger.Info("[DRY-RUN] Message would be written to sink",
			"workflow_id", e.workflowID,
			"sink_id", sinkID,
			"action", "write",
			"message_id", msg.ID(),
			"payload_len", payloadLen(msg),
		)
		return errDryRun
	}

	if e.IsSafeMode() && e.deadLetterSink != nil {
		e.logger.Warn("Safe Mode Active: diverting message to Dead Letter Sink", "workflow_id", e.workflowID, "sink_id", sinkID, "message_id", msg.ID())
		msg.SetMetadata("_hermod_safe_mode", "true")
		msg.SetMetadata("_hermod_original_sink", sinkID)
		return e.writeToDLQ(ctx, sinkID, msg)
	}

	// Pre-write validation
	if vs, ok := snk.(hermod.ValidatingSink); ok {
		if err := e.validateForSink(ctx, vs, msg, sinkID); err != nil {
			e.logger.Error("Sink pre-write validation failed", "workflow_id", e.workflowID, "sink_id", sinkID, "message_id", msg.ID(), "error", err)
			if errors.Is(err, errHaltInterrupted) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return err
			}
			if e.deadLetterSink != nil {
				e.logger.Info("Sending invalid message to Dead Letter Sink", "workflow_id", e.workflowID, "sink_id", sinkID, "message_id", msg.ID())
				msg.SetMetadata("_hermod_validation_failed", "true")
				msg.SetMetadata("_hermod_last_error", err.Error())
				return e.writeToDLQ(ctx, sinkID, msg)
			}
			return fmt.Errorf("validation error: %w", err)
		}
	}
	// Retry mechanism for Sink Write
	var lastErr error

	maxRetries := e.config.MaxRetries
	if maxRetries <= 0 {
		maxRetries = 1
	}
	retryInterval := e.config.RetryInterval

	if i >= 0 && i < len(e.sinkConfigs) {
		if e.sinkConfigs[i].MaxRetries > 0 {
			maxRetries = e.sinkConfigs[i].MaxRetries
		}
		if e.sinkConfigs[i].RetryInterval > 0 {
			retryInterval = e.sinkConfigs[i].RetryInterval
		}
	}

	// attempts counts every try, across pauses: the banner shows it.
	attempts := 0
	var writeStart time.Time
	for {
		writeStart = time.Now()
		for j := range maxRetries {
			attempts++
			var before map[string]any
			if e.traceRecorder != nil && e.config.TraceSampleRate > 0 {
				before = msg.ToMap()
			}

			idempStart := time.Now()
			err := e.waitOutBusy(ctx, sinkID, retryInterval, func() error { return snk.Write(ctx, msg) })
			if err != nil {
				lastErr = err
				telemetry.SinkWriteErrors.WithLabelValues(e.workflowID, sinkID).Inc()
				if errors.Is(err, hermod.ErrPermanent) {
					// The sink refused this message for what it is, and will refuse
					// it again: straight to the dead letter, without waiting out the
					// backoff. Not reported to the observers either — the circuit
					// breaker is one of them, and a refusal about a message says
					// nothing about whether the sink is up. Nor is the sink marked
					// reconnecting: it never disconnected.
					e.logger.Warn("Sink refused the message; another attempt would get the same answer",
						"workflow_id", e.workflowID, "sink_id", sinkID, "message_id", msg.ID(), "error", err)
					if e.deadLetterSink == nil {
						// Nothing will park it, so it goes back unacknowledged and the
						// source redelivers it. The retry backoff was what paced that;
						// returning now would turn one unsendable row into a tight loop
						// against the sink. Keep the wait, skip the calls.
						var pace time.Duration
						for k := j; k < maxRetries; k++ {
							pace += e.retryDelay(i, k, retryInterval)
						}
						select {
						case <-time.After(pace):
						case <-ctx.Done():
							span.RecordError(ctx.Err())
							span.SetStatus(codes.Error, ctx.Err().Error())
							return ctx.Err()
						}
					}
					break
				}
				for _, observe := range onAttemptError {
					if observe != nil {
						observe()
					}
				}
				e.setSinkStatus(sinkID, "reconnecting")
				e.setStatus("reconnecting:sink:" + sinkID)
				e.logger.Warn("Sink write error, retrying", "workflow_id", e.workflowID, "attempt", j+1, "sink_id", sinkID, "error", err)

				select {
				case <-time.After(e.retryDelay(i, j, retryInterval)):
					continue
				case <-ctx.Done():
					span.RecordError(ctx.Err())
					span.SetStatus(codes.Error, ctx.Err().Error())
					return ctx.Err()
				}
			}

			// The step spans every attempt and the waits between them, as a write
			// that failed for good already does below. Timed from this attempt
			// alone, a write that retried read as a few microseconds.
			e.RecordTraceStep(ctx, msg, sinkID, writeStart, before, nil)

			if j > 0 {
				e.logger.Info("Sink reconnected successfully", "workflow_id", e.workflowID, "sink_id", sinkID, "action", "reconnect")
			}
			telemetry.SinkWriteCount.WithLabelValues(e.workflowID, sinkID).Inc()
			// Record observed latency for the sink write path (captures idempotency checks when present)
			telemetry.IdempotencyLatency.WithLabelValues(e.workflowID, sinkID).Observe(time.Since(idempStart).Seconds())
			// If sink reports idempotency effect, emit metrics
			if reporter, ok := snk.(hermod.IdempotencyReporter); ok {
				if dedup, conflict := reporter.LastWriteIdempotent(); dedup || conflict {
					if dedup {
						telemetry.IdempotencyDedupTotal.WithLabelValues(e.workflowID, sinkID).Inc()
					}
					if conflict {
						telemetry.IdempotencyConflictsTotal.WithLabelValues(e.workflowID, sinkID).Inc()
					}
				}
			}
			// Debug, not Info. A successful write is the single most frequent
			// event this platform produces — one line per message means a healthy
			// pipeline's steady state is an unbounded log stream. At the soak's
			// sustained rate that is tens of thousands of lines a second, which
			// costs real money to store and buries every line worth reading.
			// Failures, retries, reconnections and drops keep their levels.
			//
			// Guarded, because the level does not stop Go evaluating the arguments:
			// payloadLen marshals a data-map message to JSON, and at the default
			// Info level that whole marshal was produced and discarded for every
			// message written.
			if debugEnabled(e.logger) {
				e.logger.Debug("Message written to sink",
					"workflow_id", e.workflowID,
					"sink_id", sinkID,
					"action", "write",
					"message_id", msg.ID(),
					"payload_len", payloadLen(msg),
				)
			}
			lastErr = nil
			break
		}
		if lastErr == nil || !e.PausesOnFailure() {
			break
		}
		// Paused: nothing moves on this path until someone decides. A retry runs
		// the whole retry loop again; a skip parks the message below.
		res, herr := e.hold(ctx, Halt{SinkID: sinkID, Error: lastErr.Error(), Attempts: attempts}, msg)
		if herr != nil {
			span.RecordError(herr)
			span.SetStatus(codes.Error, herr.Error())
			return herr
		}
		applyResolution(msg, res)
		if res.Action == HaltSkip {
			break
		}
		lastErr = nil
	}
	if lastErr != nil {
		if !errors.Is(lastErr, hermod.ErrPermanent) {
			e.logger.Error("Sink write failed after retries", "workflow_id", e.workflowID, "sink_id", sinkID, "error", lastErr)
		}
		// The step for a sink used to be recorded only after a successful
		// attempt, so a write that failed for good left the trace ending at the
		// router with every step green — which reads as a success. The step
		// spans every attempt and carries the last error.
		e.RecordTraceStep(ctx, msg, sinkID, writeStart, nil, lastErr)
		// Reported before the park, so the message is still alive. Whether
		// the park works is the dead-letter path's to say; a failed park is
		// logged there and leaves the message on the source.
		e.ReportFailure(Failure{SinkID: sinkID, Message: msg, Err: lastErr, DeadLettered: e.deadLetterSink != nil})
		span.RecordError(lastErr)
		span.SetStatus(codes.Error, lastErr.Error())
		if e.deadLetterSink != nil {
			e.logger.Info("Sending message to Dead Letter Sink", "workflow_id", e.workflowID, "sink_id", sinkID, "message_id", msg.ID())
			// The parked message says why it is there. It used to carry the
			// sink and the time and not the reason, so whoever drained the
			// queue had to find the failure in the logs.
			msg.SetMetadata("_hermod_last_error", lastErr.Error())
			// Only nil if the message really is preserved. Reporting success
			// for a park that failed is how a dead-letter sink turns into a
			// silent drop.
			return e.writeToDLQ(ctx, sinkID, msg)
		}
		return fmt.Errorf("sink write error: %w", lastErr)
	}
	return nil
}

// validateForSink asks the sink whether it would take msg. When the workflow
// pauses on a failure, a refusal pauses it, and a retry asks again, with the
// edited payload when there is one. A skip returns the refusal, marked, so the
// caller parks it.
func (e *Engine) validateForSink(ctx context.Context, vs hermod.ValidatingSink, msg hermod.Message, sinkID string) error {
	for attempt := 1; ; attempt++ {
		err := vs.Validate(ctx, msg)
		if err == nil || !e.PausesOnFailure() {
			return err
		}
		res, herr := e.hold(ctx, Halt{SinkID: sinkID, Error: err.Error(), Attempts: attempt}, msg)
		if herr != nil {
			return herr
		}
		applyResolution(msg, res)
		if res.Action == HaltSkip {
			return err
		}
	}
}

// writeBatchToSink writes a batch with retries. events is msgs cut into the
// rows of each event; when the batch fails for good, it is retried one event
// at a time, so an event is never part written. nil treats every row as an
// event of its own.
func (e *Engine) writeBatchToSink(ctx context.Context, snk hermod.BatchSink, msgs []hermod.Message, events [][]hermod.Message, sinkID string, i int) error {
	// Filter nil messages using modern slice tools
	msgs = slices.DeleteFunc(msgs, func(m hermod.Message) bool { return m == nil })

	if len(msgs) == 0 {
		return nil
	}

	ctx, span := e.startBatchSpan(ctx, msgs, sinkID)
	defer span.End()

	// Same ordering rule as writeToSink: dry-run is decided before any branch
	// that could divert a message to the dead-letter sink.
	if e.config.DryRun {
		e.logger.Info("[DRY-RUN] Batch would be written to sink",
			"workflow_id", e.workflowID,
			"sink_id", sinkID,
			"action", "write_batch",
			"batch_size", len(msgs),
		)
		return errDryRun
	}

	// Pre-write validation
	if vs, ok := snk.(hermod.ValidatingSink); ok {
		var err error
		if msgs, err = e.parkInvalidRows(ctx, vs, msgs, sinkID); err != nil || len(msgs) == 0 {
			return err
		}
	}

	if e.IsSafeMode() && e.deadLetterSink != nil {
		return e.divertBatchInSafeMode(ctx, msgs, sinkID)
	}

	if len(msgs) == 1 {
		return e.writeToSink(ctx, snk, msgs[0], sinkID, i)
	}

	lastErr, err := e.retryBatch(ctx, snk, msgs, sinkID, i)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	if lastErr == nil {
		return nil
	}

	e.logger.Error("Sink batch write failed after retries", "workflow_id", e.workflowID, "sink_id", sinkID, "error", lastErr)
	span.RecordError(lastErr)
	span.SetStatus(codes.Error, lastErr.Error())
	return e.isolateFailedBatch(ctx, snk, msgs, events, sinkID, i, lastErr)
}

// startBatchSpan starts the span of a batch write.
//
// A batch belongs to no single trace: its messages were read separately and
// each carries its own. So they are attached as links rather than as a
// parent — one arbitrary message promoted to parent would claim the batch
// belongs to that record's trace and orphan every other one.
func (e *Engine) startBatchSpan(ctx context.Context, msgs []hermod.Message, sinkID string) (context.Context, trace.Span) {
	links := make([]trace.Link, 0, len(msgs))
	for _, m := range msgs {
		if sc := trace.SpanContextFromContext(tracing.Extract(ctx, m)); sc.IsValid() {
			links = append(links, trace.Link{SpanContext: sc})
		}
	}
	return tracer.Start(ctx, "sink.write_batch",
		trace.WithLinks(links...),
		trace.WithAttributes(
			attribute.String("workflow_id", e.workflowID),
			attribute.String("sink_id", sinkID),
			attribute.Int("batch_size", len(msgs)),
		))
}

// divertBatchInSafeMode parks the whole batch, marked as safe-mode diverted.
func (e *Engine) divertBatchInSafeMode(ctx context.Context, msgs []hermod.Message, sinkID string) error {
	e.logger.Warn("Safe Mode Active: diverting batch to Dead Letter Sink", "workflow_id", e.workflowID, "sink_id", sinkID, "batch_size", len(msgs))
	for _, m := range msgs {
		if m != nil {
			m.SetMetadata("_hermod_safe_mode", "true")
			m.SetMetadata("_hermod_original_sink", sinkID)
		}
	}
	return e.writeToDLQ(ctx, sinkID, msgs...)
}

// parkInvalidRows parks the rows a validating sink refuses and returns the
// rest. Without a dead-letter sink, refused rows are dropped from the batch
// as they always were.
func (e *Engine) parkInvalidRows(ctx context.Context, vs hermod.ValidatingSink, msgs []hermod.Message, sinkID string) ([]hermod.Message, error) {
	validMsgs := make([]hermod.Message, 0, len(msgs))
	invalidMsgs := make([]hermod.Message, 0)
	for _, m := range msgs {
		if err := vs.Validate(ctx, m); err != nil {
			e.logger.Error("Sink pre-write validation failed for message in batch", "workflow_id", e.workflowID, "sink_id", sinkID, "message_id", m.ID(), "error", err)
			if e.deadLetterSink != nil {
				m.SetMetadata("_hermod_validation_failed", "true")
				m.SetMetadata("_hermod_last_error", err.Error())
				invalidMsgs = append(invalidMsgs, m)
			}
			continue
		}
		validMsgs = append(validMsgs, m)
	}
	if len(invalidMsgs) > 0 {
		if err := e.writeToDLQ(ctx, sinkID, invalidMsgs...); err != nil {
			return nil, err
		}
	}
	return validMsgs, nil
}

// retrySettings is how many times, and how far apart, sink i is retried.
func (e *Engine) retrySettings(i int) (maxRetries int, retryInterval time.Duration) {
	maxRetries = e.config.MaxRetries
	if maxRetries <= 0 {
		maxRetries = 1
	}
	retryInterval = e.config.RetryInterval
	if i >= 0 && i < len(e.sinkConfigs) {
		if e.sinkConfigs[i].MaxRetries > 0 {
			maxRetries = e.sinkConfigs[i].MaxRetries
		}
		if e.sinkConfigs[i].RetryInterval > 0 {
			retryInterval = e.sinkConfigs[i].RetryInterval
		}
	}
	return maxRetries, retryInterval
}

// batchRetryInterval is the wait after failed batch attempt j to sink i: the
// sink's own schedule when it has one, else a linear backoff on base.
func (e *Engine) batchRetryInterval(i, j int, base time.Duration) time.Duration {
	if i >= 0 && i < len(e.sinkConfigs) && len(e.sinkConfigs[i].RetryIntervals) > 0 {
		intervals := e.sinkConfigs[i].RetryIntervals
		return intervals[min(j, len(intervals)-1)]
	}
	return time.Duration(j+1) * base
}

// retryBatch writes the batch, retrying a transient failure. lastErr is the
// last failure, nil once a write succeeded; err is the context ending the
// wait between attempts.
func (e *Engine) retryBatch(ctx context.Context, snk hermod.BatchSink, msgs []hermod.Message, sinkID string, i int) (lastErr, err error) {
	maxRetries, retryInterval := e.retrySettings(i)
	// Each message's step spans every attempt and the waits between them,
	// not only the attempt that succeeded.
	start := time.Now()
	for j := range maxRetries {
		if err := e.waitOutBusy(ctx, sinkID, retryInterval, func() error { return snk.WriteBatch(ctx, msgs) }); err != nil {
			lastErr = err
			telemetry.SinkWriteErrors.WithLabelValues(e.workflowID, sinkID).Add(float64(len(msgs)))
			if errors.Is(err, hermod.ErrPermanent) {
				// Nothing in the batch can succeed on another attempt. The
				// per-event pass after this still runs, which parks each one.
				return lastErr, nil
			}
			e.setSinkStatus(sinkID, "reconnecting")
			e.setStatus("reconnecting:sink:" + sinkID)
			e.logger.Warn("Sink batch write error, retrying", "workflow_id", e.workflowID, "attempt", j+1, "sink_id", sinkID, "batch_size", len(msgs), "error", err)

			select {
			case <-time.After(e.batchRetryInterval(i, j, retryInterval)):
				continue
			case <-ctx.Done():
				return lastErr, ctx.Err()
			}
		}

		// Record trace step for each message in the batch.
		// Sampling is handled internally by RecordTraceStep.
		for _, m := range msgs {
			if m != nil {
				e.RecordTraceStep(ctx, m, sinkID, start, nil, nil)
			}
		}

		if j > 0 {
			e.logger.Info("Sink reconnected successfully", "workflow_id", e.workflowID, "sink_id", sinkID, "action", "reconnect")
		}
		telemetry.SinkWriteCount.WithLabelValues(e.workflowID, sinkID).Add(float64(len(msgs)))
		e.logger.Info("Batch written to sink",
			"workflow_id", e.workflowID,
			"sink_id", sinkID,
			"action", "write_batch",
			"batch_size", len(msgs),
		)
		return nil, nil
	}
	return lastErr, nil
}

// isolateFailedBatch is the pass after a batch failed for good: it writes the
// batch again one event at a time, never one row at a time, so the rows of an
// event are written together or parked together. Written row by row, a group
// that commits together would commit each row in a transaction of its own. A
// sink that validates rows has already parked some of them, so it keeps the
// row-by-row pass. It returns nil when every event was written or parked.
func (e *Engine) isolateFailedBatch(ctx context.Context, snk hermod.BatchSink, msgs []hermod.Message, events [][]hermod.Message, sinkID string, i int, lastErr error) error {
	e.logger.Warn("Batch write failed, attempting individual writes to isolate errors", "workflow_id", e.workflowID, "sink_id", sinkID, "batch_size", len(msgs))

	if _, rowValidating := snk.(hermod.ValidatingSink); rowValidating || events == nil {
		events = make([][]hermod.Message, 0, len(msgs))
		for _, m := range msgs {
			events = append(events, []hermod.Message{m})
		}
	}

	allSucceeded := true
	for _, rows := range events {
		// writeEventToSink parks what fails when there is a dead-letter sink,
		// so an error here means a row is nowhere.
		if err := e.writeEventToSink(ctx, snk, rows, sinkID, i); err != nil {
			allSucceeded = false
		}
	}
	if !allSucceeded {
		return fmt.Errorf("sink batch write failed and some messages could not be diverted: %w", lastErr)
	}
	return nil
}

// writeEventToSink writes the rows of one event together, with retries, and
// parks all of them in the dead-letter sink when they cannot be written. It is
// the per-event pass after a batch failed: a single row goes the usual way, and
// several go as a batch of their own, so a sink that commits a batch atomically
// commits the event atomically too.
func (e *Engine) writeEventToSink(ctx context.Context, snk hermod.BatchSink, rows []hermod.Message, sinkID string, i int) error {
	rows = slices.DeleteFunc(slices.Clone(rows), func(m hermod.Message) bool { return m == nil })
	switch len(rows) {
	case 0:
		return nil
	case 1:
		return e.writeToSink(ctx, snk, rows[0], sinkID, i)
	}

	maxRetries, retryInterval := e.retrySettings(i)
	var lastErr error
	attempts := 0
	for {
		for j := range maxRetries {
			attempts++
			lastErr = e.waitOutBusy(ctx, sinkID, retryInterval, func() error { return snk.WriteBatch(ctx, rows) })
			if lastErr == nil {
				telemetry.SinkWriteCount.WithLabelValues(e.workflowID, sinkID).Add(float64(len(rows)))
				return nil
			}
			telemetry.SinkWriteErrors.WithLabelValues(e.workflowID, sinkID).Add(float64(len(rows)))
			if errors.Is(lastErr, hermod.ErrPermanent) || j == maxRetries-1 {
				break
			}
			select {
			case <-time.After(e.retryDelay(i, j, retryInterval)):
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		if !e.PausesOnFailure() {
			break
		}
		// The rows of an event pause together, and are retried or skipped
		// together. An edit is refused for them: which row would it be?
		res, herr := e.hold(ctx, Halt{SinkID: sinkID, Error: lastErr.Error(), Attempts: attempts, Rows: len(rows)}, rows[0])
		if herr != nil {
			return herr
		}
		if res.Action == HaltSkip {
			for _, m := range rows {
				m.SetMetadata(MetaSkippedWhilePaused, "true")
			}
			break
		}
	}

	e.logger.Error("Sink could not write an event's rows; they stay together",
		"workflow_id", e.workflowID, "sink_id", sinkID, "message_id", rows[0].ID(),
		"rows", len(rows), "error", lastErr)
	e.ReportFailure(Failure{SinkID: sinkID, Message: rows[0], Err: lastErr, DeadLettered: e.deadLetterSink != nil, Count: len(rows)})
	if e.deadLetterSink == nil {
		return fmt.Errorf("sink write error: %w", lastErr)
	}
	for _, m := range rows {
		m.SetMetadata("_hermod_last_error", lastErr.Error())
	}
	return e.writeToDLQ(ctx, sinkID, rows...)
}

// refuseBundles asks the sink about each event in the batch and answers the
// ones it refuses: their rows are parked in the dead-letter sink, with the
// sink's reason, or, without one, the event fails and is not acknowledged.
// None of a refused event's rows reaches the sink. It returns the batch without
// them, reusing its backing array.
func (w *sinkWriter) refuseBundles(ctx context.Context, bv hermod.BundleValidatingSink, batch []*pendingMessage) []*pendingMessage {
	kept := batch[:0]
	var rows []hermod.Message
	for _, pm := range batch {
		rows = append(append(rows[:0], pm.msg), pm.more...)
		verr := bv.ValidateBundle(ctx, rows)
		if verr == nil {
			kept = append(kept, pm)
			continue
		}

		w.engine.logger.Warn("Sink refused an event before writing it",
			"workflow_id", w.engine.workflowID, "sink_id", w.sinkID,
			"message_id", pm.msg.ID(), "rows", len(rows), "reason", verr)
		if w.engine.PausesOnFailure() {
			var herr error
			if verr, herr = w.holdRefusal(ctx, bv, rows, verr); herr != nil {
				signalDone(pm, herr)
				releasePendingMessage(pm)
				continue
			}
			if verr == nil {
				kept = append(kept, pm)
				continue
			}
		}
		var err error
		if w.engine.deadLetterSink != nil {
			for _, m := range rows {
				m.SetMetadata("_hermod_validation_failed", "true")
				m.SetMetadata("_hermod_last_error", verr.Error())
			}
			err = w.engine.writeToDLQ(ctx, w.sinkID, rows...)
		} else {
			err = fmt.Errorf("validation error: %w", verr)
		}
		signalDone(pm, err)
		releasePendingMessage(pm)
	}
	clear(batch[len(kept):])
	return kept
}

// holdRefusal pauses on an event the sink refused, and asks again on each
// retry. It returns nil once the sink takes the event, the refusal when it is
// skipped, and an error when the engine stopped while paused.
func (w *sinkWriter) holdRefusal(ctx context.Context, bv hermod.BundleValidatingSink, rows []hermod.Message, verr error) (error, error) {
	for attempt := 1; verr != nil; attempt++ {
		res, herr := w.engine.hold(ctx, Halt{SinkID: w.sinkID, Error: verr.Error(), Attempts: attempt, Rows: len(rows)}, rows[0])
		if herr != nil {
			return verr, herr
		}
		if res.Action == HaltSkip {
			for _, m := range rows {
				m.SetMetadata(MetaSkippedWhilePaused, "true")
			}
			return verr, nil
		}
		if len(rows) == 1 {
			applyResolution(rows[0], res)
		}
		verr = bv.ValidateBundle(ctx, rows)
	}
	return nil, nil
}

func (sw *sinkWriter) checkCircuitBreaker() error {
	sw.cbMu.Lock()
	defer sw.cbMu.Unlock()

	if sw.cbStatus == "" {
		sw.cbStatus = "closed"
	}

	if sw.cbStatus == "open" {
		if time.Now().After(sw.cbOpenUntil) {
			sw.cbStatus = "half-open"
			if sw.engine != nil && sw.engine.logger != nil {
				sw.engine.logger.Info("Circuit breaker half-open", "workflow_id", sw.engine.workflowID, "sink_id", sw.sinkID)
			}
			return nil
		}
		return fmt.Errorf("circuit breaker is open for sink %s", sw.sinkID)
	}

	return nil
}

// circuitState returns the current circuit breaker status in a thread-safe way.
func (sw *sinkWriter) circuitState() string {
	sw.cbMu.Lock()
	defer sw.cbMu.Unlock()
	return sw.cbStatus
}

// recordSuccess clears the failure count and, on recovery, closes the breaker.
//
// The status notification happens AFTER cbMu is released. setSinkStatus calls
// the status listener, which calls Engine.GetStatus, which locks every sink
// writer's cbMu to read its breaker state — so notifying while holding the lock
// deadlocked the writer against itself. That froze flush(), which stopped
// draining sw.ch, which wedged the entire pipeline back to the source.
func (sw *sinkWriter) recordSuccess() {
	sw.cbMu.Lock()
	closed := false
	if sw.cbStatus == "half-open" {
		sw.cbStatus = "closed"
		closed = true
	}
	sw.cbFailCount = 0
	sw.cbMu.Unlock()

	if closed && sw.engine != nil {
		sw.engine.setSinkStatus(sw.sinkID, "active")
		if sw.engine.logger != nil {
			sw.engine.logger.Info("Circuit breaker closed after success", "workflow_id", sw.engine.workflowID, "sink_id", sw.sinkID)
		}
	}
}

// recordFailure counts a failure and opens the breaker once it passes the
// threshold. As in recordSuccess, the status notification must happen after
// cbMu is released: the listener reads Engine.GetStatus, which locks this same
// mutex.
func (sw *sinkWriter) recordFailure() {
	sw.cbMu.Lock()

	cbCfg := sw.snapshotConfig()
	threshold := cbCfg.CircuitBreakerThreshold
	if threshold <= 0 {
		threshold = 5 // Default threshold
	}

	interval := cbCfg.CircuitBreakerInterval
	if interval <= 0 {
		interval = 1 * time.Minute
	}

	coolDown := cbCfg.CircuitBreakerCoolDown
	if coolDown <= 0 {
		coolDown = 30 * time.Second
	}

	now := time.Now()
	if time.Since(sw.cbLastFailure) > interval && sw.cbStatus == "closed" {
		sw.cbFailCount = 1
	} else {
		sw.cbFailCount++
	}

	sw.cbLastFailure = now

	opened := false
	var failCount int
	var openUntil time.Time
	if sw.cbFailCount >= threshold || sw.cbStatus == "half-open" {
		sw.cbStatus = "open"
		sw.cbOpenUntil = now.Add(coolDown)
		opened, failCount, openUntil = true, sw.cbFailCount, sw.cbOpenUntil
	}
	sw.cbMu.Unlock()

	if opened && sw.engine != nil {
		sw.engine.setSinkStatus(sw.sinkID, "error:circuit_breaker_open")
		if sw.engine.logger != nil {
			sw.engine.logger.Error("Circuit breaker opened", "workflow_id", sw.engine.workflowID, "sink_id", sw.sinkID, "fail_count", failCount, "open_until", openUntil)
		}
	}
}

// fill is how full the sink's queue is, from 0 to 1, against what can
// actually reach it: messages waiting in its channels plus those it holds in
// a batch, over the smaller of the channels' capacity and the engine's
// in-flight limit. A message keeps its in-flight slot until its write
// returns, so the in-flight limit is the most that can ever be waiting; read
// against the channel's capacity alone, a sink that never returned showed
// 127 of 1000, 12.7%. false when the writer has no channel yet.
func (w *sinkWriter) fill(inflight int) (float64, bool) {
	waiting, capacity := 0, 0
	if w.ch != nil {
		waiting, capacity = len(w.ch), cap(w.ch)
	}
	for _, sh := range w.shards {
		waiting += len(sh)
		capacity += cap(sh)
	}
	if capacity <= 0 {
		return 0, false
	}
	if inflight > 0 && inflight < capacity {
		capacity = inflight
	}
	f := float64(int64(waiting)+w.held.Load()) / float64(capacity)
	return min(max(f, 0), 1), true
}

// snapshotConfig returns a copy of the writer's config under the same lock
// UpdateSinkConfig takes to write it.
//
// updateMu already existed and the write side already used it; the read sides
// did not, so editing a sink on a running workflow raced the writer goroutine.
// The race detector caught it on UpdateSinkConfig vs runOn reading
// w.config.BatchSize, but every other w.config read had the same problem.
// Config is a plain struct, so a copy under the lock is both correct and cheap
// enough to take once per call rather than per field.
func (sw *sinkWriter) snapshotConfig() config.SinkConfig {
	sw.updateMu.RLock()
	defer sw.updateMu.RUnlock()
	return sw.config
}

// shutdownSpill stops the spill-buffer consumer (if any) and waits for it to
// fully return. It must be called before w.ch is closed so the consumer can
// never send on a closed channel. It is safe to call when no spill consumer is
// running.
func (w *sinkWriter) shutdownSpill() {
	w.updateMu.RLock()
	cancel := w.spillCancel
	w.updateMu.RUnlock()
	if cancel != nil {
		cancel()
	}
	w.spillWg.Wait()
}

// setupSpillBuffer eagerly creates the spill-to-disk buffer. It is called
// synchronously by the runner during sinkWriter construction, before any
// producer or writer goroutine starts, so that w.spillBuffer can be read by the
// producer path (enqueueWithStrategy) without a data race.
func (w *sinkWriter) setupSpillBuffer() {
	spillCfg := w.snapshotConfig()
	if spillCfg.BackpressureStrategy != config.BPSpillToDisk {
		return
	}
	path := spillCfg.SpillPath
	if path == "" {
		path = ".hermod-spill-" + w.sinkID
	}
	maxSize := spillCfg.SpillMaxSize
	if maxSize <= 0 {
		maxSize = 100 * 1024 * 1024 // 100MB default
	}
	spill, err := buffer.NewFileBuffer(path, maxSize)
	if err != nil {
		if w.engine != nil && w.engine.logger != nil {
			w.engine.logger.Error("Failed to initialize spill buffer", "sink_id", w.sinkID, "path", path, "error", err)
		}
		return
	}
	w.spillBuffer = spill
}

// startSpillConsumer starts the spill-buffer consumer (once) under a dedicated
// child context tracked by spillWg, so it can be stopped and waited for before
// w.ch is closed. The consumer re-enqueues spilled messages into w.ch; a late
// send on a closed channel would otherwise race/panic.
func (w *sinkWriter) startSpillConsumer(ctx context.Context) {
	consumer, ok := w.spillBuffer.(hermod.Consumer)
	if !ok {
		return
	}
	spillCtx, cancel := context.WithCancel(ctx)
	w.updateMu.Lock()
	w.spillCancel = cancel
	w.updateMu.Unlock()
	w.spillWg.Go(func() {
		defer func() {
			if p := recover(); p != nil {
				if w.engine != nil && w.engine.logger != nil {
					w.engine.logger.Error("Panic in spill buffer consumer", "sink_id", w.sinkID, "panic", p)
				}
			}
		}()
		_ = consumer.Consume(spillCtx, func(ctx context.Context, msg hermod.Message) error {
			// Try to put back into the main channel. Since we are spilling, we
			// want to prioritize messages in sw.ch but also drain the spill
			// buffer when there is room.
			pm := acquirePendingMessage(msg)
			select {
			case w.ch <- pm:
				// Successfully re-enqueued
				return nil
			case <-ctx.Done():
				releasePendingMessage(pm)
				return ctx.Err()
			}
		})
	})
}

func (w *sinkWriter) run(ctx context.Context) {
	// Start the spill consumer once (it feeds back into the single w.ch).
	w.startSpillConsumer(ctx)

	if w.useShards && w.shardCount > 1 && len(w.shards) == w.shardCount {
		// Spawn a run loop per shard channel
		for i := range w.shardCount {
			ch := w.shards[i]
			w.shardWg.Go(func() {
				w.runOn(ctx, ch)
			})
		}
		w.shardWg.Wait()
		return
	}
	// Fallback: single channel
	w.runOn(ctx, w.ch)
}

// drainBudget is how long shutdown work is allowed to keep going.
//
// An operator-set DrainTimeout is honoured when it fits inside the process-wide
// budget and clamped when it does not: a per-sink setting must not be able to
// push the whole stop past the orchestrator's grace period, because being
// SIGKILLed mid-drain loses more than giving up early does.
func drainBudget(e *Engine) time.Duration {
	budget := config.Shutdown()
	if e == nil {
		return budget.Drain
	}
	return budget.ClampDrain(e.config.DrainTimeout)
}

// drainWriteContext returns a context detached from the (already cancelled)
// engine context and bounded by the drain budget, for shutdown work that must
// still be attempted but must also terminate.
func drainWriteContext(parent context.Context, drainTimeout time.Duration) (context.Context, context.CancelFunc) {
	if drainTimeout <= 0 {
		drainTimeout = config.Shutdown().Drain
	}
	return context.WithTimeout(context.WithoutCancel(parent), drainTimeout)
}

func (w *sinkWriter) runOn(ctx context.Context, input <-chan *pendingMessage) {
	defer func() {
		if r := recover(); r != nil {
			if w.engine != nil && w.engine.logger != nil {
				w.engine.logger.Error("Panic in sink writer runOn", "sink_id", w.sinkID, "panic", r, "stack", string(debug.Stack()))
			}
		}
	}()
	// Batch sizing state is kept goroutine-local, from one snapshot taken under
	// the lock rather than field-by-field off the shared struct.
	cfg := w.snapshotConfig()
	batchSize := max(cfg.BatchSize, 1)
	w.currentBatchSize.Store(int64(batchSize))
	batchTimeout := cfg.BatchTimeout
	if batchTimeout == 0 {
		batchTimeout = 100 * time.Millisecond
	}

	// Reuse slices to minimize allocations in the hot loop.
	batch := make([]*pendingMessage, 0, batchSize)
	msgsReuse := make([]hermod.Message, 0, batchSize)
	// eventsReuse is msgsReuse cut at the edges of its pending messages: the
	// rows of one event each. A failed batch is retried one event at a time.
	eventsReuse := make([][]hermod.Message, 0, batchSize)
	var batchBytes int
	ticker := time.NewTicker(batchTimeout)
	defer ticker.Stop()

	// Sink writes run on a context detached from the engine's.
	//
	// The engine context governs whether to keep *accepting* work, not whether
	// to finish work already accepted. Handing it to sink writes conflated the
	// two: on shutdown it is cancelled, so every sink that honours cancellation
	// — which is most of them — refused immediately, and messages already taken
	// from the source (often already acknowledged to it) were lost during the
	// very drain that exists to deliver them. Detaching also saves the write
	// that is already in flight at the moment of cancellation, which a
	// swap-on-shutdown could not.
	//
	// Unbounded detachment would hang shutdown behind a wedged sink, so the
	// drain budget is armed when shutdown begins and cancels whatever is left.
	writeCtx, writeCancel := context.WithCancel(context.WithoutCancel(ctx))
	defer writeCancel()

	// The budget has to be armed independently of the loop below. This
	// goroutine can be parked *inside* a sink write when cancellation arrives,
	// and a timer started from the loop would then never run — the write that
	// needs cancelling is the very thing preventing the loop from arming it.
	// That deadlocks shutdown behind exactly the wedged sink the budget exists
	// to escape. The watcher exits with writeCtx, which the defer above always
	// cancels, so it cannot outlive this call.
	go func() {
		select {
		case <-ctx.Done():
		case <-writeCtx.Done():
			return
		}
		t := time.NewTimer(drainBudget(w.engine))
		defer t.Stop()
		select {
		case <-t.C:
			writeCancel()
		case <-writeCtx.Done():
		}
	}()

	// shutdown is ctx.Done(), nilled once observed: a cancelled context's Done
	// channel stays ready forever, so leaving it in the select would spin the
	// loop hot instead of letting it drain.
	shutdown := ctx.Done()

	flush := func() {
		if len(batch) == 0 {
			return
		}
		// Every path out of flush has answered the whole batch, written or
		// refused, so its messages stop counting as held when it returns.
		defer w.held.Add(-int64(len(batch)))

		start := time.Now()
		if err := w.checkCircuitBreaker(); err != nil {
			for _, pm := range batch {
				signalDone(pm, err)
				releasePendingMessage(pm)
			}
			batch = batch[:0]
			batchBytes = 0
			return
		}

		// A sink that judges each event as a whole sees it before anything is
		// written; the events it refuses are answered here and leave the batch.
		// A dry run writes nothing, so there is nothing to refuse.
		if bv, ok := w.sink.(hermod.BundleValidatingSink); ok && !w.engine.config.DryRun {
			batch = w.refuseBundles(writeCtx, bv, batch)
			if len(batch) == 0 {
				batchBytes = 0
				return
			}
		}

		// Reuse the messages slice
		msgsReuse = msgsReuse[:0]
		for _, pm := range batch {
			msgsReuse = append(msgsReuse, pm.msg)
			msgsReuse = append(msgsReuse, pm.more...)
		}
		eventsReuse = eventsReuse[:0]
		end := 0
		for _, pm := range batch {
			start := end
			end += 1 + len(pm.more)
			eventsReuse = append(eventsReuse, msgsReuse[start:end:end])
		}

		var err error
		transientFailure := false
		observeAttemptErr := func() { transientFailure = true }
		// healthFailure is a failure that says the sink may be down. A
		// permanent refusal is not one: see hermod.ErrPermanent.
		healthFailure := false
		var perMsgErr []error
		isBatch := false
		if bs, ok := w.sink.(hermod.BatchSink); ok && len(msgsReuse) > 1 {
			isBatch = true
			err = w.engine.writeBatchToSink(writeCtx, bs, msgsReuse, eventsReuse, w.sinkID, w.index)
			healthFailure = err != nil && !errors.Is(err, hermod.ErrPermanent)
		} else {
			// One answer per pending message, not per row: a bundle's rows
			// are written one by one here and any of them refused fails the
			// event they all belong to.
			perMsgErr = make([]error, len(batch))
			for i, pm := range batch {
				write := func(m hermod.Message) {
					e := w.engine.writeToSink(writeCtx, w.sink, m, w.sinkID, w.index, observeAttemptErr)
					if e == nil {
						return
					}
					perMsgErr[i] = errors.Join(perMsgErr[i], e)
					err = e
					if !errors.Is(e, hermod.ErrPermanent) {
						healthFailure = true
					}
				}
				write(pm.msg)
				for _, m := range pm.more {
					write(m)
				}
			}
		}

		switch {
		case isDryRunSkip(err):
			// The sink was never called, so this run is evidence of nothing.
			// Recording it either way would have a dry run trip the circuit
			// breaker, or reset one that had legitimately opened.
		case healthFailure || transientFailure:
			w.recordFailure()
		case err != nil:
			// Only permanent refusals: the sink answered and refused the
			// message. That is evidence of neither a failing sink nor a
			// healthy one, so the breaker is left as it is.
		default:
			w.recordSuccess()
		}

		if isBatch {
			for _, pm := range batch {
				signalDone(pm, err)
				releasePendingMessage(pm)
			}
		} else {
			for i := range batch {
				signalDone(batch[i], perMsgErr[i])
				releasePendingMessage(batch[i])
			}
		}

		if cfg.AdaptiveBatching {
			duration := time.Since(start)
			if err == nil {
				if duration < batchTimeout/2 && len(input) > 0 {
					increment := max(int(float64(batchSize)*0.05), 1)
					batchSize += increment
					if batchSize > 5000 {
						batchSize = 5000
					}
				} else if duration > time.Duration(float64(batchTimeout)*0.8) {
					batchSize = max(int(float64(batchSize)*0.9), 1)
				}
			} else {
				batchSize = max(int(float64(batchSize)*0.5), 1)
			}
			w.currentBatchSize.Store(int64(batchSize))
		}

		batch = batch[:0]
		batchBytes = 0
	}

	for {
		// Resilience: Recover from panics in the processing loop and restart.
		exit := func() bool {
			defer func() {
				if r := recover(); r != nil {
					w.engine.logger.Error("Panic in sinkWriter.runOn, restarting shard loop", "sink_id", w.sinkID, "error", r, "stack", string(debug.Stack()))
					time.Sleep(1 * time.Second)
				}
			}()

			for {
				select {
				case pm, ok := <-input:
					if !ok {
						flush()
						return true // input closed
					}
					// Take a local reference to the message to avoid data races if
					// the owner releases the pendingMessage concurrently.
					msg := pm.msg
					if msg != nil {
						batch = append(batch, pm)
						w.held.Add(1)
						// Only when something reads it. Summing payload sizes
						// through Payload() copied every message's bytes to
						// add up an integer that nothing consumed unless
						// batch-by-bytes was configured — which it is not by
						// default. It was the single largest allocation site
						// in the engine: 1.86 GB out of 4.9 GB.
						if cfg.BatchBytes > 0 {
							batchBytes += payloadLen(msg)
							for _, m := range pm.more {
								batchBytes += payloadLen(m)
							}
						}
						if len(batch) >= batchSize || (cfg.BatchBytes > 0 && batchBytes >= cfg.BatchBytes) {
							flush()
						}
					} else {
						// Message already released by owner (e.g. timeout)
						signalDone(pm, errors.New("message released before processing"))
						releasePendingMessage(pm)
					}
				case <-ticker.C:
					flush()
				case <-shutdown:
					// Shutdown has begun. Do NOT return here: the runner cancels
					// the context first and only afterwards — once every in-flight
					// sender has finished — closes this input channel. Returning
					// now abandons everything still queued, which the source has
					// already handed over and in many cases already acknowledged.
					// The `!ok` branch above is what actually completes the drain.
					shutdown = nil
					flush()
				}
			}
		}()
		if exit {
			return
		}
	}
}

// enqueueWithStrategy sends the pending message into the appropriate channel (single or sharded)
// according to the configured backpressure strategy.
func (w *sinkWriter) enqueueWithStrategy(ctx context.Context, pm *pendingMessage, strategy config.BackpressureStrategy) {
	target := w.pickShard(pm.msg)
	if strategy == "" {
		strategy = config.BPBlock
	}
	switch strategy {
	case config.BPDropOldest:
		select {
		case target <- pm:
			// enqueued
		default:
			// drop one oldest from this shard, then try again
			select {
			case old := <-target:
				if old != nil {
					// Signal the eviction to the owning goroutine. We also call
					// releasePendingMessage here to ensure the pooled object is
					// returned even if the owner has already timed out. The
					// atomic released flag in releasePendingMessage safely
					// prevents double-release.
					signalDone(old, errors.New("dropped due to backpressure (drop_oldest)"))
					releasePendingMessage(old)
				}
				telemetry.BackpressureDropTotal.WithLabelValues(w.engine.workflowID, w.sinkID, string(config.BPDropOldest)).Inc()
			default:
			}
			select {
			case target <- pm:
			default:
				signalDone(pm, errors.New("dropped due to backpressure (drop_oldest - overflow)"))
				releasePendingMessage(pm)
				telemetry.BackpressureDropTotal.WithLabelValues(w.engine.workflowID, w.sinkID, string(config.BPDropOldest)).Inc()
			}
		}
	case config.BPDropNewest:
		select {
		case target <- pm:
		default:
			signalDone(pm, errors.New("dropped due to backpressure (drop_newest)"))
			releasePendingMessage(pm)
			telemetry.BackpressureDropTotal.WithLabelValues(w.engine.workflowID, w.sinkID, string(config.BPDropNewest)).Inc()
		}
	case config.BPSampling:
		rate := w.snapshotConfig().SamplingRate
		if rate <= 0 {
			rate = 0.5
		}
		if rand.Float64() > rate {
			signalDone(pm, errors.New("dropped due to sampling"))
			releasePendingMessage(pm)
			telemetry.BackpressureDropTotal.WithLabelValues(w.engine.workflowID, w.sinkID, string(config.BPSampling)).Inc()
		} else {
			select {
			case target <- pm:
			default:
				w.enqueueOrDrain(ctx, target, pm)
			}
		}
	case config.BPSpillToDisk:
		select {
		case target <- pm:
			// enqueued in memory
		default:
			// A bundle is not spilled: the spill buffer reloads rows one at a
			// time, and rows that must land in one batch cannot come back that
			// way. It waits for room instead, as BPBlock does.
			if w.spillBuffer != nil && len(pm.more) == 0 {
				// Spill the raw message so we can reload later. Produce takes
				// ownership of the message and releases it back to the pool, so
				// detach it from pm first; otherwise releasePendingMessage (called
				// by the owning goroutine after pm.done) would release it a second
				// time, recycling the message while it is still being read
				// elsewhere (use-after-free / data race).
				//
				// The order matters and used to be wrong: Produce ran while
				// pm.msg was still set, so between Produce releasing the message
				// and the detach on the next line, the owning goroutine could
				// call releasePendingMessage and release it a second time. Rare,
				// scheduling-dependent, and exactly the over-release the
				// TestMain tripwire kept reporting.
				msg := pm.msg
				pm.msg = nil
				err := w.spillBuffer.Produce(ctx, msg)
				if err != nil {
					signalDone(pm, fmt.Errorf("spill to disk failed: %w", err))
				} else {
					signalDone(pm, nil)
				}
				releasePendingMessage(pm)
				telemetry.BackpressureSpillTotal.WithLabelValues(w.engine.workflowID, w.sinkID).Inc()
			} else {
				// Fallback: block like BPBlock
				select {
				case target <- pm:
				case <-ctx.Done():
					signalDone(pm, ctx.Err())
					releasePendingMessage(pm)
				}
			}
		}
	default: // BPBlock
		select {
		case target <- pm:
		default:
			w.enqueueOrDrain(ctx, target, pm)
		}
	}
}

// enqueueOrDrain hands the message to the writer, and on shutdown keeps trying
// for the drain budget instead of dropping it.
//
// Giving up the moment the engine context is cancelled loses messages at the
// door: they have already been taken from the source — often already
// acknowledged to it — but never reach the writer, so the writer's own drain
// never sees them. Blocking is safe here because the writer keeps consuming
// until its channel is closed, and the runner only closes that channel after
// every sender has returned. The budget is what keeps it from becoming an
// unbounded wait behind a wedged sink.
func (sw *sinkWriter) enqueueOrDrain(ctx context.Context, target chan *pendingMessage, pm *pendingMessage) {
	select {
	case target <- pm:
		return
	case <-ctx.Done():
	}

	var drainTimeout time.Duration
	if sw.engine != nil {
		drainTimeout = sw.engine.config.DrainTimeout
	}
	enqCtx, cancel := drainWriteContext(ctx, drainTimeout)
	defer cancel()

	select {
	case target <- pm:
	case <-enqCtx.Done():
		signalDone(pm, enqCtx.Err())
		releasePendingMessage(pm)
	}
}

func (w *sinkWriter) pickShard(msg hermod.Message) chan *pendingMessage {
	if !w.useShards || w.shardCount <= 1 || len(w.shards) != w.shardCount {
		return w.ch
	}
	// Shard key precedence: an operator-named metadata field, then the message's
	// ordering key.
	//
	// The message ID used to be the fallback, and for a CDC message that ID is
	// its LSN — unique per change — so every change to one row hashed to a
	// different shard. Sharding was scattering exactly the messages it was meant
	// to keep together, and the per-key ordering the shards exist to provide was
	// never actually delivered for the source that needs it most.
	//
	// A message with no key of either sort has no order to keep, and goes to a
	// random shard so unkeyed traffic still spreads.
	var key string
	if w.shardKeyMeta != "" && msg != nil {
		// MetadataValue, not Metadata: the latter clones the map, and this runs
		// once per message per sink. Not MetadataRef either — this function runs
		// in the per-sink enqueue goroutines runner.go fans out with swg.Go, so
		// the message is held by one goroutine per target while the sinks'
		// workers write delivery markers onto it. Indexing the live map here
		// raced those writes.
		if v, ok := hermod.MetadataValue(msg, w.shardKeyMeta); ok && v != "" {
			key = v
		}
	}
	if key == "" {
		key = hermod.OrderingKey(msg)
	}
	if key == "" {
		// fallback to random shard
		return w.shards[rand.Intn(w.shardCount)]
	}
	// FNV-1a hash (using pool to avoid allocations)
	h := fnvPool.Get().(hash.Hash32)
	h.Reset()
	_, _ = h.Write([]byte(key))
	idx := int(h.Sum32() % uint32(w.shardCount))
	fnvPool.Put(h)
	return w.shards[idx]
}

// payloadSizer is implemented by messages that can report their payload size
// without handing over a copy of it.
type payloadSizer interface {
	PayloadLen() int
}

// payloadLen returns len(msg.Payload()) without copying the payload when the
// message supports it. It is an optional interface rather than a method on
// hermod.Message so that out-of-tree Message implementations keep compiling.
func payloadLen(msg hermod.Message) int {
	if s, ok := msg.(payloadSizer); ok {
		return s.PayloadLen()
	}
	return len(msg.Payload())
}

// debugLeveler is implemented by loggers that can say whether Debug output is
// wanted before one is built.
type debugLeveler interface {
	DebugEnabled() bool
}

// debugEnabled reports whether it is worth building a Debug line for lg.
//
// A logger that cannot answer is assumed to want the line: dropping output
// because we could not ask is a worse failure than the work this avoids.
func debugEnabled(lg hermod.Logger) bool {
	if lg == nil {
		return false
	}
	if d, ok := lg.(debugLeveler); ok {
		return d.DebugEnabled()
	}
	return true
}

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
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/engine/config"
)

// MetaSkippedWhilePaused marks a message someone skipped while the workflow
// was paused on it. The parked copy keeps it, so a later replay can warn that
// the changes after it were written first.
const MetaSkippedWhilePaused = "_hermod_skipped_while_paused"

// StatusPausedOnFailure is the engine status of a workflow paused on a
// message that failed for good, waiting for someone to retry or skip it.
const StatusPausedOnFailure = "paused:failure"

// haltPayloadCap bounds the payload a halt carries to the observer. The
// message itself is held whole; this is only what is shown and edited.
const haltPayloadCap = 1 << 20

var (
	// ErrNoSuchHalt answers a decision for a pause that is not the current
	// one: it ended, or was never this engine's.
	ErrNoSuchHalt = errors.New("the workflow is not paused on that message")
	// ErrHaltDecided answers a second decision for the same pause.
	ErrHaltDecided = errors.New("that pause has already been answered")
	// ErrHaltNotEditable answers a retry with a payload of its own for a
	// message that cannot take one.
	ErrHaltNotEditable = errors.New("this message cannot be edited: its payload was too large to keep whole, or several rows failed together")
	// errHaltInterrupted is what a paused write returns when the workflow
	// stops. The message is not acknowledged, so the source sends it again,
	// first, on the next start.
	errHaltInterrupted = errors.New("the workflow stopped while paused on a failed message; it stays on the source")
)

// HaltAction is what someone decided about a paused message.
type HaltAction string

const (
	// HaltRetry tries the message again from where it failed, with Payload in
	// place of its own when that is set.
	HaltRetry HaltAction = "retry"
	// HaltSkip parks the message in the dead letters and goes on.
	HaltSkip HaltAction = "skip"
)

// Resolution answers a Halt.
type Resolution struct {
	Action HaltAction
	// Payload, on a retry, replaces the message's payload.
	Payload []byte
	// By names who decided, for the log.
	By string
}

// Halt is a workflow paused on a message that failed for good. Only one is
// current at a time; a second failure meanwhile waits its turn.
type Halt struct {
	ID string
	At time.Time
	// NodeID is the step that failed it; SinkID the sink, for a write.
	NodeID string
	SinkID string
	Error  string
	// Attempts is how many times the message has failed, every retry and
	// every earlier pause included.
	Attempts  int
	MessageID string
	Operation string
	Table     string
	Schema    string
	Payload   []byte
	// Truncated says Payload was cut at the cap. It cannot be edited then.
	Truncated bool
	// Editable says a retry may carry a payload of its own: the payload is
	// whole, it is one row, and the message can take a new payload.
	Editable bool
	// Rows is how many rows fail together: an event whose rows are written
	// together is paused together. Its payload is the first row's.
	Rows int
}

// HaltObserver hears each pause as it starts. It runs on the paused path, so
// it must not block for long.
type HaltObserver func(Halt)

// ResumeObserver hears each pause as it ends with a decision.
type ResumeObserver func(Halt, Resolution)

// halts is the engine's pause state.
type halts struct {
	initOnce sync.Once
	// slot admits one pause at a time.
	slot chan struct{}

	mu     sync.Mutex
	cur    *Halt
	decide chan Resolution
	// gate is shut (non-nil, open channel) while paused, and closed on the
	// way out, which lets every waiter through at once.
	gate chan struct{}
	// stop ends a pause when the engine stops.
	stop <-chan struct{}

	onHalt   HaltObserver
	onResume ResumeObserver
}

func (h *halts) init() {
	h.initOnce.Do(func() { h.slot = make(chan struct{}, 1) })
}

// SetHaltObserver registers what hears a pause start and end. Set before
// Start.
func (e *Engine) SetHaltObserver(onHalt HaltObserver, onResume ResumeObserver) {
	e.halts.mu.Lock()
	defer e.halts.mu.Unlock()
	e.halts.onHalt, e.halts.onResume = onHalt, onResume
}

// setHaltStop ends any pause when stop closes. The runner sets it to its own
// context: a sink writer writes on a detached context, which a stop does not
// cancel.
func (e *Engine) setHaltStop(stop <-chan struct{}) {
	e.halts.mu.Lock()
	defer e.halts.mu.Unlock()
	e.halts.stop = stop
}

// PausesOnFailure reports whether a message that fails for good pauses the
// workflow. A dry run writes nothing, so it never pauses.
func (e *Engine) PausesOnFailure() bool {
	return e != nil && e.config.OnFailure == config.OnFailurePause && !e.config.DryRun
}

// CurrentHalt returns the pause the workflow is in, if any.
func (e *Engine) CurrentHalt() (Halt, bool) {
	e.halts.mu.Lock()
	defer e.halts.mu.Unlock()
	if e.halts.cur == nil {
		return Halt{}, false
	}
	return *e.halts.cur, true
}

// Resolve answers the pause id. It returns ErrNoSuchHalt when id is not the
// current pause and ErrHaltDecided when it was already answered.
func (e *Engine) Resolve(id string, r Resolution) error {
	switch r.Action {
	case HaltRetry, HaltSkip:
	default:
		return fmt.Errorf("unknown decision %q", r.Action)
	}
	e.halts.mu.Lock()
	defer e.halts.mu.Unlock()
	if e.halts.cur == nil || e.halts.cur.ID != id {
		return ErrNoSuchHalt
	}
	if r.Payload != nil && !e.halts.cur.Editable {
		return ErrHaltNotEditable
	}
	select {
	case e.halts.decide <- r:
		return nil
	default:
		return ErrHaltDecided
	}
}

// waitWhilePaused holds a message back at the start of its walk while the
// workflow is paused, so nothing new starts behind the failed one.
func (e *Engine) waitWhilePaused(ctx context.Context) error {
	e.halts.mu.Lock()
	gate, stop := e.halts.gate, e.halts.stop
	e.halts.mu.Unlock()
	if gate == nil {
		return nil
	}
	select {
	case <-gate:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-stop:
		return errHaltInterrupted
	}
}

// paused reports whether the workflow is paused now, for the stall watchdog:
// a paused workflow is waiting for a person, not stuck.
func (e *Engine) paused() bool {
	e.halts.mu.Lock()
	defer e.halts.mu.Unlock()
	return e.halts.cur != nil
}

// hold pauses the workflow on msg, which failed for good as h describes, and
// waits for a decision. It returns an error, and the message stays on the
// source, when ctx ends or the engine stops first.
func (e *Engine) hold(ctx context.Context, h Halt, msg hermod.Message) (Resolution, error) {
	e.halts.init()
	e.halts.mu.Lock()
	stop := e.halts.stop
	e.halts.mu.Unlock()

	// One pause at a time. A second failure meanwhile waits here, and pauses
	// in its turn if the first decision does not clear its cause.
	select {
	case e.halts.slot <- struct{}{}:
	case <-ctx.Done():
		return Resolution{}, ctx.Err()
	case <-stop:
		return Resolution{}, errHaltInterrupted
	}
	defer func() { <-e.halts.slot }()

	h = e.describeHalt(h, msg)
	e.pauses.begin(time.Now())
	decide := make(chan Resolution, 1)
	e.halts.mu.Lock()
	e.halts.cur, e.halts.decide, e.halts.gate = &h, decide, make(chan struct{})
	onHalt, onResume := e.halts.onHalt, e.halts.onResume
	e.halts.mu.Unlock()

	e.logger.Warn("Paused on a failed message; nothing after it is written until it is retried or skipped",
		"workflow_id", e.workflowID, "node_id", h.NodeID, "sink_id", h.SinkID,
		"message_id", h.MessageID, "attempts", h.Attempts, "error", h.Error)
	e.setStatus(StatusPausedOnFailure)
	if onHalt != nil {
		onHalt(h)
	}

	r, err := awaitDecision(ctx, decide, stop)
	e.pauses.end(time.Now())
	e.endHalt()
	if err != nil {
		return Resolution{}, err
	}
	e.logger.Info("Resumed from a pause", "workflow_id", e.workflowID,
		"message_id", h.MessageID, "decision", string(r.Action), "by", r.By, "edited", r.Payload != nil)
	e.setStatus("running")
	if onResume != nil {
		onResume(h, r)
	}
	return r, nil
}

// awaitDecision waits for someone to answer, the context to end or the
// engine to stop.
func awaitDecision(ctx context.Context, decide <-chan Resolution, stop <-chan struct{}) (Resolution, error) {
	select {
	case r := <-decide:
		return r, nil
	case <-ctx.Done():
		return Resolution{}, ctx.Err()
	case <-stop:
		return Resolution{}, errHaltInterrupted
	}
}

// endHalt clears the pause and opens the gate, which lets every message
// waiting to start through at once.
func (e *Engine) endHalt() {
	e.halts.mu.Lock()
	gate := e.halts.gate
	e.halts.cur, e.halts.decide, e.halts.gate = nil, nil, nil
	e.halts.mu.Unlock()
	close(gate)
}

// describeHalt fills in the parts of h that come from the message.
func (e *Engine) describeHalt(h Halt, msg hermod.Message) Halt {
	h.ID = uuid.NewString()
	h.At = time.Now().UTC()
	h.Rows = max(h.Rows, 1)
	if msg == nil {
		return h
	}
	h.MessageID = msg.ID()
	h.Operation = string(msg.Operation())
	h.Table = msg.Table()
	h.Schema = msg.Schema()
	p := msg.Payload()
	if len(p) > haltPayloadCap {
		p, h.Truncated = p[:haltPayloadCap], true
	}
	h.Payload = append([]byte(nil), p...)
	_, settable := msg.(payloadSetter)
	h.Editable = settable && !h.Truncated && h.Rows == 1
	return h
}

// HoldNodeFailure pauses the workflow on a message a step failed for good,
// when the workflow pauses on a failure, and returns the decision. ok is false
// when the workflow does not pause; the caller then does what it did before.
// A retry with a payload has already set it on msg.
func (e *Engine) HoldNodeFailure(ctx context.Context, nodeID string, msg hermod.Message, cause error, attempts int) (r Resolution, ok bool, err error) {
	if !e.PausesOnFailure() || cause == nil {
		return Resolution{}, false, nil
	}
	r, err = e.hold(ctx, Halt{NodeID: nodeID, Error: cause.Error(), Attempts: attempts}, msg)
	if err != nil {
		return Resolution{}, true, err
	}
	applyResolution(msg, r)
	return r, true, nil
}

// applyResolution sets a retry's payload on msg, or marks a skipped one.
func applyResolution(msg hermod.Message, r Resolution) {
	if msg == nil {
		return
	}
	switch {
	case r.Action == HaltSkip:
		msg.SetMetadata(MetaSkippedWhilePaused, "true")
	case r.Payload != nil:
		if ps, ok := msg.(payloadSetter); ok {
			ps.SetPayload(r.Payload)
		}
	}
}

// payloadSetter is a message whose payload can be replaced.
type payloadSetter interface{ SetPayload([]byte) }

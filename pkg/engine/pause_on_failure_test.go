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
	"testing"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/buffer"
	"github.com/gsoultan/hermod/pkg/comm/message"
	"github.com/gsoultan/hermod/pkg/engine/config"
)

// healingSink fails until healed, and keeps what it was finally given.
type healingSink struct {
	mu      sync.Mutex
	healed  bool
	err     error
	written [][]byte
}

func (s *healingSink) Write(_ context.Context, m hermod.Message) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.healed {
		return s.err
	}
	s.written = append(s.written, append([]byte(nil), m.Payload()...))
	return nil
}
func (s *healingSink) Ping(context.Context) error { return nil }
func (s *healingSink) Close() error               { return nil }

func (s *healingSink) heal() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.healed = true
}

func (s *healingSink) got() [][]byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([][]byte(nil), s.written...)
}

// pausingEngine is an engine set to pause on a failure, with a dead-letter
// sink so a skip has somewhere to park, and an observer that hands over each
// halt.
func pausingEngine(t *testing.T, dlq hermod.Sink) (*Engine, <-chan Halt) {
	t.Helper()
	eng := NewEngine(nil, nil, nil)
	eng.SetLogger(&testLogger{})
	cfg := config.DefaultConfig()
	cfg.MaxRetries = 2
	cfg.RetryInterval = time.Millisecond
	cfg.OnFailure = config.OnFailurePause
	eng.SetConfig(cfg)
	eng.SetDeadLetterSink(dlq)
	halts := make(chan Halt, 4)
	eng.SetHaltObserver(func(h Halt) { halts <- h }, nil)
	return eng, halts
}

func waitHalt(t *testing.T, halts <-chan Halt) Halt {
	t.Helper()
	select {
	case h := <-halts:
		return h
	case <-time.After(5 * time.Second):
		t.Fatal("the engine never paused on the failed write")
		return Halt{}
	}
}

func failingMessage(t *testing.T, id, payload string) hermod.Message {
	t.Helper()
	msg := message.AcquireMessage()
	t.Cleanup(msg.Release)
	msg.SetID(id)
	msg.SetTable("orders")
	msg.SetPayload([]byte(payload))
	return msg
}

// Before this mode, a write that failed for good was parked and acknowledged,
// or left unacknowledged while later messages went on being written. Either
// way a later change to the same row could land first: an update failed, the
// delete after it went through, and replaying the update brought the row back.
// Paused, the write does not return until someone decides; retried after the
// cause is fixed, it is written, and only then does the caller go on.
func TestAPausedWriteWaitsAndIsWrittenWhenRetried(t *testing.T) {
	sink := &healingSink{err: errors.New(`column "discount_pct" does not exist`)}
	dlq := &parkingSink{}
	eng, halts := pausingEngine(t, dlq)
	msg := failingMessage(t, "m-1", `{"id":1}`)

	done := make(chan error, 1)
	go func() { done <- eng.writeToSink(context.Background(), sink, msg, "sink-a", -1) }()

	h := waitHalt(t, halts)
	if h.SinkID != "sink-a" || h.MessageID != "m-1" || h.Table != "orders" {
		t.Errorf("halt = %+v; want it to say which sink and which message", h)
	}
	if h.Error == "" || string(h.Payload) != `{"id":1}` {
		t.Errorf("halt = %+v; want the error and the payload, for the banner and the editor", h)
	}
	if got, ok := eng.CurrentHalt(); !ok || got.ID != h.ID {
		t.Errorf("CurrentHalt = %+v, %v; want the halt just reported", got, ok)
	}
	select {
	case err := <-done:
		t.Fatalf("writeToSink returned %v while paused; nothing should move until someone decides", err)
	case <-time.After(50 * time.Millisecond):
	}

	sink.heal()
	if err := eng.Resolve(h.ID, Resolution{Action: HaltRetry}); err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("writeToSink = %v after a retry that went through", err)
	}
	if n := len(sink.got()); n != 1 {
		t.Errorf("the sink holds %d messages, want 1", n)
	}
	if dlq.parked != 0 {
		t.Errorf("parked %d messages; a retried message is delivered, not parked", dlq.parked)
	}
	if _, ok := eng.CurrentHalt(); ok {
		t.Error("the workflow is still paused after the retry went through")
	}
}

// An edited retry writes what the person typed in place of the payload that
// failed.
func TestAnEditedRetryWritesTheEditedPayload(t *testing.T) {
	sink := &healingSink{err: errors.New("bad value")}
	eng, halts := pausingEngine(t, &parkingSink{})
	msg := failingMessage(t, "m-1", `{"discount_pct":10}`)

	done := make(chan error, 1)
	go func() { done <- eng.writeToSink(context.Background(), sink, msg, "sink-a", -1) }()
	h := waitHalt(t, halts)
	sink.heal()
	if err := eng.Resolve(h.ID, Resolution{Action: HaltRetry, Payload: []byte(`{"discount":10}`)}); err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("writeToSink = %v", err)
	}
	got := sink.got()
	if len(got) != 1 || string(got[0]) != `{"discount":10}` {
		t.Errorf("the sink got %q, want the edited payload", got)
	}
}

// A retry that fails again pauses again, with the new attempt's error, rather
// than letting the message through or dropping it.
func TestARetryThatFailsAgainPausesAgain(t *testing.T) {
	sink := &healingSink{err: errors.New("still down")}
	eng, halts := pausingEngine(t, &parkingSink{})
	msg := failingMessage(t, "m-1", `{}`)

	done := make(chan error, 1)
	go func() { done <- eng.writeToSink(context.Background(), sink, msg, "sink-a", -1) }()
	first := waitHalt(t, halts)
	if err := eng.Resolve(first.ID, Resolution{Action: HaltRetry}); err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	second := waitHalt(t, halts)
	if second.ID == first.ID {
		t.Error("the second pause reused the first one's id, so a late answer to the first could resolve it")
	}
	if second.Attempts <= first.Attempts {
		t.Errorf("attempts went %d then %d; the banner counts them", first.Attempts, second.Attempts)
	}
	if err := eng.Resolve(first.ID, Resolution{Action: HaltSkip}); !errors.Is(err, ErrNoSuchHalt) {
		t.Errorf("answering a pause that is over = %v, want ErrNoSuchHalt", err)
	}
	if err := eng.Resolve(second.ID, Resolution{Action: HaltSkip}); err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("writeToSink = %v after a skip", err)
	}
}

// Skipping is the only way past a message without delivering it, and it
// never drops it: it is parked in the dead letters, and the caller is told it
// is handled, so the source moves on.
func TestASkippedMessageIsParkedAndTheWriteReturns(t *testing.T) {
	sink := &healingSink{err: errors.New("bad")}
	dlq := &parkingSink{}
	eng, halts := pausingEngine(t, dlq)
	msg := failingMessage(t, "m-1", `{}`)

	done := make(chan error, 1)
	go func() { done <- eng.writeToSink(context.Background(), sink, msg, "sink-a", -1) }()
	h := waitHalt(t, halts)
	if err := eng.Resolve(h.ID, Resolution{Action: HaltSkip}); err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("writeToSink = %v; a parked message is handled", err)
	}
	if dlq.parked != 1 {
		t.Errorf("parked %d, want 1", dlq.parked)
	}
	if v, _ := hermod.MetadataValue(msg, MetaSkippedWhilePaused); v != "true" {
		t.Error("the parked copy does not say it was skipped while paused, so a later replay cannot warn about order")
	}
	if len(sink.got()) != 0 {
		t.Error("a skipped message reached the sink")
	}
}

// Stopping the workflow while it is paused must not hang the stop, and must
// not count the message as handled: it stays on the source and comes back
// first on the next start.
func TestStoppingWhilePausedLeavesTheMessageOnTheSource(t *testing.T) {
	sink := &healingSink{err: errors.New("bad")}
	eng, halts := pausingEngine(t, &parkingSink{})
	msg := failingMessage(t, "m-1", `{}`)
	stop := make(chan struct{})
	eng.setHaltStop(stop)

	done := make(chan error, 1)
	go func() { done <- eng.writeToSink(context.Background(), sink, msg, "sink-a", -1) }()
	waitHalt(t, halts)
	close(stop)
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("writeToSink = nil after a stop; the message would be acknowledged without being written")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("stopping the engine did not end the pause")
	}
}

// While paused, nothing new starts: a message that reaches the gate waits
// there until the pause is answered.
func TestNothingNewStartsWhilePaused(t *testing.T) {
	sink := &healingSink{err: errors.New("bad")}
	eng, halts := pausingEngine(t, &parkingSink{})
	msg := failingMessage(t, "m-1", `{}`)
	go func() { _ = eng.writeToSink(context.Background(), sink, msg, "sink-a", -1) }()
	h := waitHalt(t, halts)

	passed := make(chan error, 1)
	go func() { passed <- eng.waitWhilePaused(context.Background()) }()
	select {
	case <-passed:
		t.Fatal("a new message started while the workflow was paused")
	case <-time.After(50 * time.Millisecond):
	}
	sink.heal()
	if err := eng.Resolve(h.ID, Resolution{Action: HaltRetry}); err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	select {
	case err := <-passed:
		if err != nil {
			t.Fatalf("gate = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the gate stayed shut after the pause was answered")
	}
}

// The other two choices keep today's behaviour: no pause.
func TestWithoutPauseAFailedWriteDoesNotWait(t *testing.T) {
	for _, mode := range []string{config.OnFailureDeadLetter, config.OnFailureLeaveOnSource, ""} {
		t.Run(mode, func(t *testing.T) {
			sink := &healingSink{err: errors.New("bad")}
			eng := engineWithRetries(t, 2)
			cfg := eng.config
			cfg.OnFailure = mode
			eng.SetConfig(cfg)
			if mode == config.OnFailureDeadLetter {
				eng.SetDeadLetterSink(&parkingSink{})
			}
			halted := false
			eng.SetHaltObserver(func(Halt) { halted = true }, nil)
			msg := failingMessage(t, "m-1", `{}`)
			_ = eng.writeToSink(context.Background(), sink, msg, "sink-a", -1)
			if halted {
				t.Error("paused although the workflow is not set to pause")
			}
		})
	}
}

// orderSource emits an UPDATE and then a DELETE of the same row, and records
// which of them the engine acknowledged.
type orderSource struct {
	mu    sync.Mutex
	n     int
	acked []string
}

func (s *orderSource) Read(ctx context.Context) (hermod.Message, error) {
	s.mu.Lock()
	s.n++
	i := s.n
	s.mu.Unlock()
	if i > 2 {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	m := message.AcquireMessage()
	m.SetMetadata(hermod.MetaOrderingKey, "public.orders:48213")
	if i == 1 {
		m.SetID("update")
		m.SetOperation(hermod.OpUpdate)
	} else {
		m.SetID("delete")
		m.SetOperation(hermod.OpDelete)
	}
	return m, nil
}

func (s *orderSource) Ack(_ context.Context, m hermod.Message) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.acked = append(s.acked, m.ID())
	return nil
}
func (s *orderSource) Ping(context.Context) error { return nil }
func (s *orderSource) Close() error               { return nil }

func (s *orderSource) ackedIDs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.acked...)
}

// refuseUpdates fails every UPDATE until healed and records what it wrote.
type refuseUpdates struct {
	mu      sync.Mutex
	healed  bool
	written []string
}

func (s *refuseUpdates) Write(_ context.Context, m hermod.Message) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if m.Operation() == hermod.OpUpdate && !s.healed {
		return errors.New(`column "discount_pct" does not exist`)
	}
	s.written = append(s.written, m.ID())
	return nil
}
func (s *refuseUpdates) Ping(context.Context) error { return nil }
func (s *refuseUpdates) Close() error               { return nil }

func (s *refuseUpdates) got() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.written...)
}

// The case this mode exists for: an UPDATE of a row fails, and the DELETE of
// the same row comes after it. Parked or left on the source, the DELETE went
// through and the UPDATE, replayed later, brought the row back. Paused, the
// DELETE is not written, and not acknowledged, until the UPDATE is.
func TestAPauseKeepsALaterChangeToTheSameRowBehindTheFailedOne(t *testing.T) {
	src := &orderSource{}
	snk := &refuseUpdates{}
	eng := NewEngine(src, []hermod.Sink{snk}, buffer.NewRingBuffer(16))
	eng.SetLogger(&testLogger{})
	cfg := config.DefaultConfig()
	cfg.MaxRetries = 1
	cfg.RetryInterval = time.Millisecond
	cfg.OnFailure = config.OnFailurePause
	eng.SetConfig(cfg)
	eng.SetDeadLetterSink(&parkingSink{})
	halts := make(chan Halt, 4)
	eng.SetHaltObserver(func(h Halt) { halts <- h }, nil)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = eng.Start(ctx) }()
	t.Cleanup(func() { cancel(); <-done })

	h := waitHalt(t, halts)
	if h.MessageID != "update" {
		t.Fatalf("paused on %q, want the update", h.MessageID)
	}
	time.Sleep(100 * time.Millisecond)
	if got := snk.got(); len(got) != 0 {
		t.Fatalf("the sink got %v while paused on the update; the delete overtook it", got)
	}
	if got := src.ackedIDs(); len(got) != 0 {
		t.Fatalf("acknowledged %v while paused; the source would move past the update", got)
	}

	snk.mu.Lock()
	snk.healed = true
	snk.mu.Unlock()
	if err := eng.Resolve(h.ID, Resolution{Action: HaltRetry}); err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	deadline := time.After(5 * time.Second)
	for len(snk.got()) < 2 {
		select {
		case <-deadline:
			t.Fatalf("after the retry the sink holds %v, want update then delete", snk.got())
		case <-time.After(10 * time.Millisecond):
		}
	}
	if got := snk.got(); got[0] != "update" || got[1] != "delete" {
		t.Errorf("the sink got %v, want [update delete]", got)
	}
}

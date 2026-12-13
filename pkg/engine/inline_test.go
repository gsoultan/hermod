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
	"testing"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/message"
	"github.com/gsoultan/hermod/pkg/engine/config"
)

// scriptedSink fails the first `fail` writes with err, then succeeds.
type scriptedSink struct {
	fail   int
	err    error
	writes int
	answer map[string]any
}

func (s *scriptedSink) Write(ctx context.Context, msg hermod.Message) error {
	_, err := s.WriteAnswer(ctx, msg)
	return err
}

func (s *scriptedSink) WriteAnswer(_ context.Context, _ hermod.Message) (map[string]any, error) {
	s.writes++
	if s.writes <= s.fail {
		return nil, s.err
	}
	return s.answer, nil
}

func (s *scriptedSink) AnswerField() string        { return "sent" }
func (s *scriptedSink) Ping(context.Context) error { return nil }
func (s *scriptedSink) Close() error               { return nil }

// writeOnly has no answer to give.
type writeOnly struct{ writes int }

func (s *writeOnly) Write(context.Context, hermod.Message) error { s.writes++; return nil }
func (s *writeOnly) Ping(context.Context) error                  { return nil }
func (s *writeOnly) Close() error                                { return nil }

func inlineEngine(snk hermod.Sink, retries int) *Engine {
	e := NewEngine(nil, []hermod.Sink{snk}, nil)
	e.SetIDs("wf", "src", []string{"snk"})
	e.SetSinkConfigs([]config.SinkConfig{{MaxRetries: retries, RetryInterval: time.Millisecond}})
	return e
}

func inlineMsg() hermod.Message {
	m := message.AcquireMessage()
	m.SetID("m-1")
	return m
}

// An inline write used to be tried once: the sink's retry settings applied
// only to the background writers, so a brief network error on a chained sink
// failed the record that a normal sink would have retried.
func TestWriteInlineRetriesATransientFailure(t *testing.T) {
	snk := &scriptedSink{fail: 2, err: errors.New("connection reset"), answer: map[string]any{"message_id": "x"}}
	e := inlineEngine(snk, 3)
	msg := inlineMsg()
	defer msg.Release()

	res, err := e.WriteInline(t.Context(), 0, msg, true)
	if err != nil {
		t.Fatalf("WriteInline: %v", err)
	}
	if snk.writes != 3 || res.Attempts != 3 {
		t.Fatalf("writes %d, attempts %d; want 3 and 3", snk.writes, res.Attempts)
	}
	if res.Answer["message_id"] != "x" {
		t.Fatalf("answer = %v", res.Answer)
	}
}

func TestWriteInlineGivesUpAfterTheLastAttempt(t *testing.T) {
	snk := &scriptedSink{fail: 10, err: errors.New("timeout")}
	e := inlineEngine(snk, 3)
	msg := inlineMsg()
	defer msg.Release()

	res, err := e.WriteInline(t.Context(), 0, msg, true)
	if err == nil || snk.writes != 3 || res.Attempts != 3 {
		t.Fatalf("err %v, writes %d, attempts %d; want an error after 3", err, snk.writes, res.Attempts)
	}
}

// A refusal is about the message, not the sink: another attempt gets the same
// answer, so it fails at once.
func TestWriteInlineDoesNotRetryARefusal(t *testing.T) {
	snk := &scriptedSink{fail: 10, err: fmt.Errorf("template rejected: %w", hermod.ErrPermanent)}
	e := inlineEngine(snk, 5)
	msg := inlineMsg()
	defer msg.Release()

	_, err := e.WriteInline(t.Context(), 0, msg, true)
	if !errors.Is(err, hermod.ErrPermanent) || snk.writes != 1 {
		t.Fatalf("err %v after %d writes; want the refusal after 1", err, snk.writes)
	}
}

func TestWriteInlineStopsWaitingWhenTheWorkflowStops(t *testing.T) {
	snk := &scriptedSink{fail: 10, err: errors.New("down")}
	e := NewEngine(nil, []hermod.Sink{snk}, nil)
	e.SetIDs("wf", "src", []string{"snk"})
	e.SetSinkConfigs([]config.SinkConfig{{MaxRetries: 5, RetryInterval: time.Hour}})
	msg := inlineMsg()
	defer msg.Release()

	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(20*time.Millisecond, cancel)
	start := time.Now()
	_, err := e.WriteInline(ctx, 0, msg, true)
	if err == nil || time.Since(start) > 5*time.Second {
		t.Fatalf("err %v after %v; want the stop to end the wait", err, time.Since(start))
	}
}

// Without an answer field the plain Write runs: a sink pays nothing for
// supporting answers when nobody reads them.
func TestWriteInlineWithoutAnAnswerUsesWrite(t *testing.T) {
	snk := &writeOnly{}
	e := inlineEngine(snk, 1)
	msg := inlineMsg()
	defer msg.Release()

	res, err := e.WriteInline(t.Context(), 0, msg, true)
	if err != nil || snk.writes != 1 || res.Answer != nil {
		t.Fatalf("err %v, writes %d, answer %v", err, snk.writes, res.Answer)
	}
}

func TestWriteInlineRefusesAnUnknownSink(t *testing.T) {
	e := inlineEngine(&writeOnly{}, 1)
	msg := inlineMsg()
	defer msg.Release()
	if _, err := e.WriteInline(t.Context(), 3, msg, false); err == nil {
		t.Fatal("a sink index past the end was accepted")
	}
}

// An inline write went around the sink's circuit breaker: an open breaker
// stopped the background writers from hammering a sink that was down, while
// every chained record still called it, and a run of inline failures never
// opened the breaker either.
func TestWriteInlineHonoursTheCircuitBreaker(t *testing.T) {
	snk := &scriptedSink{fail: 100, err: errors.New("down")}
	e := inlineEngine(snk, 1)
	sw := &sinkWriter{engine: e, sinkID: "snk", config: config.SinkConfig{CircuitBreakerThreshold: 2}}
	e.sinkWriters = []*sinkWriter{sw}
	msg := inlineMsg()
	defer msg.Release()

	for range 2 {
		_, _ = e.WriteInline(t.Context(), 0, msg, false)
	}
	if sw.circuitState() != "open" {
		t.Fatalf("breaker %q after two inline failures; want open", sw.circuitState())
	}
	writes := snk.writes
	if _, err := e.WriteInline(t.Context(), 0, msg, false); err == nil || snk.writes != writes {
		t.Errorf("err %v, writes %d -> %d; an open breaker must stop the call", err, writes, snk.writes)
	}
}

// A sequential sink with nothing after it asks for no answer. Its write goes
// through the engine for the sink's retries and breaker, and must stay as
// cheap as calling the sink: no allocation per message.
func BenchmarkWriteInlineWithoutAnswer(b *testing.B) {
	e := inlineEngine(&writeOnly{}, 3)
	msg := inlineMsg()
	b.ReportAllocs()
	for b.Loop() {
		if _, err := e.WriteInline(b.Context(), 0, msg, false); err != nil {
			b.Fatal(err)
		}
	}
}

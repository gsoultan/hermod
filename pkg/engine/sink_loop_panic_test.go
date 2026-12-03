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
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/buffer"
	"github.com/gsoultan/hermod/pkg/comm/guard"
)

// panickingConsumer is a buffer whose drain side has a bug in it.
type panickingConsumer struct {
	*buffer.RingBuffer
}

func (panickingConsumer) Consume(context.Context, hermod.Handler) error {
	panic("a bug in the buffer's drain")
}

// A panic in the loop that drains the buffer into the sinks used to be
// recovered and dropped: the loop returned, the source kept reading into a
// buffer nothing emptied, the status stayed "running", and the only sign was
// the stall watchdog a minute later — which could not say why. The panic must
// end the workflow at once, with the status saying so, the way a panic in the
// source loop does.
func TestAPanicInTheSinkLoopFailsTheWorkflowAtOnce(t *testing.T) {
	eng := NewEngine(&mockSource{}, []hermod.Sink{&mockSink{}}, panickingConsumer{buffer.NewRingBuffer(10)})
	eng.SetWorkflowID("wf-sink-loop-panic")

	errCh := make(chan error, 1)
	go func() { errCh <- eng.Start(t.Context()) }()

	select {
	case err := <-errCh:
		if err == nil || !strings.Contains(err.Error(), "panic") {
			t.Fatalf("Start returned %v, want an error naming the panic", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the workflow kept running after its sink loop panicked")
	}
	if status := eng.GetStatus().EngineStatus; !strings.HasPrefix(status, "Error") {
		t.Errorf("status is %q, want it to say the workflow failed", status)
	}
}

// reportsAPanicSource is a source whose own background goroutine panicked and
// was recovered, so Read hands the engine the panic as an error.
type reportsAPanicSource struct{ mockSource }

func (*reportsAPanicSource) Read(context.Context) (hermod.Message, error) {
	return nil, fmt.Errorf("source read: %w", &guard.PanicError{Where: "test reader", Value: "bad record"})
}

// A panic a connector recovered on its own goroutine is not a dropped
// connection, and reconnecting to it forever would hide it behind
// "reconnecting:source". It fails the workflow, so the registry reports it and
// starts it again from where the source last confirmed.
func TestAPanicReportedByTheSourceFailsTheWorkflow(t *testing.T) {
	eng := NewEngine(&reportsAPanicSource{}, []hermod.Sink{&mockSink{}}, buffer.NewRingBuffer(10))
	eng.SetWorkflowID("wf-source-reported-panic")

	errCh := make(chan error, 1)
	go func() { errCh <- eng.Start(t.Context()) }()

	select {
	case err := <-errCh:
		if !guard.IsPanic(err) {
			t.Fatalf("Start returned %v, want the source's panic", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the workflow kept reconnecting to a source that had panicked")
	}
	if status := eng.GetStatus().EngineStatus; !strings.HasPrefix(status, "Error") {
		t.Errorf("status is %q, want it to say the workflow failed", status)
	}
}

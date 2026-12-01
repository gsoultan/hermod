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
	"strings"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/buffer"

	"github.com/gsoultan/hermod/pkg/comm/message"
)

// A failed message used to reach only the log and, when the workflow keeps
// them, the dead letters. Nothing gathered failures per step, so the only way
// to find out which flows were failing was to open them one at a time.
func TestReportFailureReachesTheObserver(t *testing.T) {
	e := &Engine{}
	var got []Failure
	e.SetFailureObserver(func(f Failure) { got = append(got, f) })

	m := message.AcquireMessage()
	defer m.Release()
	m.SetID("m-1")
	cause := errors.New("lookup timed out")

	e.ReportFailure(Failure{NodeID: "n1", Message: m, Err: cause, DeadLettered: true})

	if len(got) != 1 {
		t.Fatalf("observer heard %d failures, want 1", len(got))
	}
	f := got[0]
	if f.NodeID != "n1" || f.MessageID != "m-1" || !errors.Is(f.Err, cause) || !f.DeadLettered || f.Count != 1 {
		t.Fatalf("observer heard %+v", f)
	}
	if f.Message != nil {
		t.Fatal("the message must not escape the call: it is released after it")
	}
}

func TestReportFailureWithoutObserverOrErrorIsANoOp(t *testing.T) {
	e := &Engine{}
	e.ReportFailure(Failure{NodeID: "n1", Err: errors.New("x")}) // no observer: must not panic

	heard := 0
	e.SetFailureObserver(func(Failure) { heard++ })
	e.ReportFailure(Failure{NodeID: "n1"}) // no error: nothing failed
	if heard != 0 {
		t.Fatalf("a report without an error was heard %d times", heard)
	}
}

// A sink write that failed for good is the other half of "which flows are
// failing": a step that fails is reported by the traversal, a sink here.
func TestAFailedSinkWriteIsReportedAsAFailure(t *testing.T) {
	src := &oneShotSource{}
	sink := &failingSink{err: errors.New("connection refused")}

	eng := NewEngine(src, []hermod.Sink{sink}, buffer.NewRingBuffer(8))
	eng.SetLogger(&testLogger{})
	eng.SetIDs("wf-failing-sink", "src", []string{"snk-1"})
	eng.config.MaxRetries = 1
	eng.config.RetryInterval = time.Millisecond

	heard := make(chan Failure, 4)
	eng.SetFailureObserver(func(f Failure) { heard <- f })

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	go func() { _ = eng.Start(ctx) }()

	select {
	case f := <-heard:
		if f.SinkID != "snk-1" || f.MessageID != "m-1" || f.DeadLettered {
			t.Fatalf("heard %+v, want sink snk-1, message m-1, not kept", f)
		}
		if f.Err == nil || !strings.Contains(f.Err.Error(), "connection refused") {
			t.Fatalf("heard error %v, want the sink's own", f.Err)
		}
	case <-ctx.Done():
		t.Fatal("a sink write that failed for good was never reported")
	}
}

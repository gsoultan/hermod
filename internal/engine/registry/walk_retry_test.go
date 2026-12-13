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
	"errors"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/comm/message"
)

// flakySink fails its first failures writes with err, then succeeds.
type flakySink struct {
	failures int
	err      error
	calls    int
}

func (f *flakySink) Write(context.Context, hermod.Message) error {
	f.calls++
	if f.calls <= f.failures {
		return f.err
	}
	return nil
}
func (f *flakySink) Ping(context.Context) error { return nil }
func (f *flakySink) Close() error               { return nil }

func walkMessage(t *testing.T) hermod.Message {
	t.Helper()
	m := message.AcquireMessage()
	t.Cleanup(func() { message.ReleaseMessage(m) })
	return m
}

// TestAWalkRetriesAContinuingSinksWrite: a replayed or resumed message that
// meets a destination's passing hiccup used to fail at once, sending a
// message the live run would have delivered down the Failed output. The walk
// now retries as the workflow is configured to.
func TestAWalkRetriesAContinuingSinksWrite(t *testing.T) {
	snk := &flakySink{failures: 2, err: errors.New("connection reset")}
	policy := walkRetryPolicy(storage.Workflow{MaxRetries: 3, RetryInterval: "1ms"})
	ws := &walkSinks{sinks: []hermod.Sink{snk}, byNode: map[string]int{"n": 0}, retry: policy}

	res, ok, err := ws.write(t.Context(), "n", walkMessage(t), false)
	if !ok || err != nil {
		t.Fatalf("write: ok %v, err %v; want it to succeed on the third attempt", ok, err)
	}
	if res.Attempts != 3 || snk.calls != 3 {
		t.Fatalf("attempts %d, calls %d; want 3 of each", res.Attempts, snk.calls)
	}
}

// TestAWalkDoesNotRetryARefusal: a refused message is refused again; trying
// once more only repeats the refusal, and for a send could repeat the send.
func TestAWalkDoesNotRetryARefusal(t *testing.T) {
	snk := &flakySink{failures: 5, err: errors.Join(hermod.ErrPermanent, errors.New("bad payload"))}
	ws := &walkSinks{sinks: []hermod.Sink{snk}, byNode: map[string]int{"n": 0},
		retry: walkRetryPolicy(storage.Workflow{MaxRetries: 5, RetryInterval: "1ms"})}

	res, _, err := ws.write(t.Context(), "n", walkMessage(t), false)
	if err == nil || res.Attempts != 1 || snk.calls != 1 {
		t.Fatalf("attempts %d, calls %d, err %v; want one attempt and the refusal", res.Attempts, snk.calls, err)
	}
}

// TestWalkRetryPolicyDefaults: a workflow that sets nothing retries as the
// engine does by default.
func TestWalkRetryPolicyDefaults(t *testing.T) {
	p := walkRetryPolicy(storage.Workflow{})
	if p.attempts != 3 || p.interval != 100*time.Millisecond {
		t.Fatalf("policy %+v, want 3 attempts at 100ms", p)
	}
}

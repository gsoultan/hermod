// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package advanced

import (
	"context"
	"testing"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/message"
)

// rateCtx is the context the transformation node gives a transformer: the
// node ID only. The workflow travels on the message, as the engine stamps it.
func rateCtx(t *testing.T, workflow, node string) context.Context {
	return context.WithValue(context.WithValue(t.Context(), hermod.NodeIDKey, node), workflowOfTest{}, workflow)
}

type workflowOfTest struct{}

func allowed(ctx context.Context, t *testing.T, tr *RateLimitTransformer, config map[string]any, key string) bool {
	t.Helper()
	msg := message.AcquireMessage()
	defer message.ReleaseMessage(msg)
	msg.SetData("user", key)
	if wf, _ := ctx.Value(workflowOfTest{}).(string); wf != "" {
		msg.SetMetadata("_hermod_workflow_id", wf)
	}
	out, err := tr.Transform(ctx, msg, config)
	if err != nil {
		t.Fatal(err)
	}
	return out != nil
}

// The transformer is one instance shared by every workflow, and its limiter
// was keyed by the message's key alone ("default" without a key field). Two
// workflows with a Rate Limit node therefore shared one budget: a busy one
// starved the other, and each rewrote the other's limit on every message.
// The node ID alone does not separate them either: a duplicated or promoted
// workflow keeps its node IDs. The workflow is read from the message, where
// the engine stamps it; the node's context does not carry it.
func TestRateLimit_EachNodeHasItsOwnBudget(t *testing.T) {
	tr := &RateLimitTransformer{}
	config, _ := tr.Prepare(map[string]any{"mps": 1.0, "burst": 1.0, "strategy": "drop"})

	a, b := rateCtx(t, "wf-a", "n1"), rateCtx(t, "wf-b", "n1")
	if !allowed(a, t, tr, config, "") {
		t.Fatal("first message of workflow a dropped")
	}
	if !allowed(b, t, tr, config, "") {
		t.Fatal("workflow b's first message was dropped: it spent workflow a's budget")
	}
}

// With a key field, a limiter was kept for every value ever seen (every user,
// every device) for as long as Hermod ran. A limiter idle long enough to be
// full again is the same as a new one, so it is dropped.
func TestRateLimit_IdleKeysAreDropped(t *testing.T) {
	clock := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	tr := &RateLimitTransformer{now: func() time.Time { return clock }}
	config, _ := tr.Prepare(map[string]any{"mps": 10.0, "strategy": "drop", "keyField": "user"})
	ctx := rateCtx(t, "wf", "n")

	for i := range 1000 {
		allowed(ctx, t, tr, config, string(rune('a'+i%26))+time.Duration(i).String())
		clock = clock.Add(time.Second)
	}
	n := 0
	tr.limiters.Range(func(_, _ any) bool { n++; return true })
	if n > 700 {
		t.Fatalf("%d limiters kept for 1000 keys used once each over 1000s, want the idle ones dropped", n)
	}
}

// A limit below one message a second with no burst made a burst of int(0.5),
// zero, and rate.Limiter.Wait refuses every request larger than its burst:
// every record failed with "exceeds limiter's burst 0" and nothing got through.
func TestRateLimit_SlowLimitStillLetsMessagesThrough(t *testing.T) {
	tr := &RateLimitTransformer{}
	config, _ := tr.Prepare(map[string]any{"mps": 0.5})
	if !allowed(rateCtx(t, "wf", "n"), t, tr, config, "") {
		t.Fatal("the first message under a 0.5/s limit was not let through")
	}
}

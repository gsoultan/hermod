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
	"fmt"
	"math"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/transformer"

	"github.com/gsoultan/hermod/pkg/infra/evaluator"
	"golang.org/x/time/rate"
)

func init() {
	transformer.Register("rate_limit", &RateLimitTransformer{})
}

type RateLimitTransformer struct {
	// limiters holds a *limiterEntry per workflow, node and key. The
	// transformer is one instance shared by every workflow, so the workflow
	// and node are part of the key: without them every Rate Limit node shared
	// one budget, and each rewrote the others' limit on every message.
	limiters sync.Map

	// lastSweep is when, in UnixNano, idle limiters were last dropped.
	lastSweep atomic.Int64
	// now is time.Now unless a test sets a clock.
	now func() time.Time
}

type limiterEntry struct {
	limiter  *rate.Limiter
	lastUsed atomic.Int64 // UnixNano
}

// rateLimiterIdle is how long a limiter goes unused before it is dropped. With
// a key field, one was kept for every value ever seen, for as long as Hermod
// ran. A limiter idle this long has refilled to its burst unless its limit is
// below one message per ten minutes, and a new, full one then behaves the same.
const rateLimiterIdle = 10 * time.Minute

func (t *RateLimitTransformer) clock() time.Time {
	if t.now != nil {
		return t.now()
	}
	return time.Now()
}

// sweep drops the limiters idle for longer than rateLimiterIdle, at most once
// a minute. One in use as it is dropped is simply replaced by a new, full one.
func (t *RateLimitTransformer) sweep(now time.Time) {
	last := t.lastSweep.Load()
	if now.UnixNano()-last < int64(time.Minute) || !t.lastSweep.CompareAndSwap(last, now.UnixNano()) {
		return
	}
	cutoff := now.Add(-rateLimiterIdle).UnixNano()
	t.limiters.Range(func(k, v any) bool {
		if e, ok := v.(*limiterEntry); !ok || e.lastUsed.Load() < cutoff {
			t.limiters.Delete(k)
		}
		return true
	})
}

func (t *RateLimitTransformer) Prepare(config map[string]any) (map[string]any, error) {
	mps, _ := evaluator.ToFloat64(config["mps"])
	if mps <= 0 {
		mps = 100
	}
	config["_parsed_mps"] = mps

	burst, _ := evaluator.ToFloat64(config["burst"])
	if burst <= 0 {
		burst = mps
	}
	config["_parsed_burst"] = burst

	return config, nil
}

func (t *RateLimitTransformer) Transform(ctx context.Context, msg hermod.Message, config map[string]any) (hermod.Message, error) {
	if msg == nil {
		return nil, nil
	}

	var mps float64
	if v, ok := config["_parsed_mps"].(float64); ok {
		mps = v
	} else {
		mps, _ = evaluator.ToFloat64(config["mps"])
		if mps <= 0 {
			mps = 100
		}
	}

	var burst float64
	if v, ok := config["_parsed_burst"].(float64); ok {
		burst = v
	} else {
		burst, _ = evaluator.ToFloat64(config["burst"])
		if burst <= 0 {
			burst = mps
		}
	}

	// A burst under one refuses every Wait ("exceeds limiter's burst 0"), which
	// is what a limit below one message a second with no burst used to make.
	burstN := max(1, int(math.Ceil(burst)))

	// The workflow comes from the message, where the engine stamps it: the
	// transformation node puts only the node ID in the context, and node IDs
	// survive duplicating or promoting a workflow, so they alone would leave
	// the copies sharing one budget.
	workflowID, _ := hermod.MetadataValue(msg, "_hermod_workflow_id")
	if workflowID == "" {
		workflowID, _ = ctx.Value(hermod.WorkflowIDKey).(string)
	}
	nodeID, _ := ctx.Value(hermod.NodeIDKey).(string)
	key := workflowID + ":" + nodeID + ":"
	// Optional: rate limit per specific field value (e.g. per user_id)
	field, _ := config["keyField"].(string)
	if field != "" {
		if val := evaluator.EvaluateField(msg, field); val != nil {
			key += fmt.Sprintf("%v", val)
		}
	}

	now := t.clock()
	t.sweep(now)
	entry, ok := t.limiters.Load(key)
	if !ok {
		entry, _ = t.limiters.LoadOrStore(key, &limiterEntry{limiter: rate.NewLimiter(rate.Limit(mps), burstN)})
	}
	e, ok := entry.(*limiterEntry)
	if !ok {
		return nil, fmt.Errorf("rate limit: limiter for %q has type %T", key, entry)
	}
	e.lastUsed.Store(now.UnixNano())
	limiter := e.limiter

	// Update limit if it changed in config (limiters are shared between messages)
	if limiter.Limit() != rate.Limit(mps) {
		limiter.SetLimit(rate.Limit(mps))
	}
	if limiter.Burst() != burstN {
		limiter.SetBurst(burstN)
	}

	strategy, _ := config["strategy"].(string) // "wait" or "drop"
	if strategy == "drop" {
		if !limiter.AllowN(now, 1) {
			return nil, nil // Drop message
		}
	} else {
		// Wait
		if err := limiter.Wait(ctx); err != nil {
			return nil, err
		}
	}

	return msg, nil
}

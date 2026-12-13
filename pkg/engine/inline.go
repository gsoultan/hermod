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
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/engine/telemetry"
)

// InlineResult is what an inline write reports to the step that ran it.
type InlineResult struct {
	// Answer is the sink's answer, capped, or nil when the sink gives none or
	// none was asked for.
	Answer map[string]any
	// Attempts counts every try, the successful one included.
	Attempts int
	// Duration covers every attempt and the waits between them.
	Duration time.Duration
}

// WriteInline writes msg to sink i on the caller's goroutine, the way a step
// that continues after its write needs it: the steps after it wait for the
// outcome. It retries with the sink's own settings, as the background writers
// do; a refusal (hermod.ErrPermanent) is not retried, a busy sink is waited
// out, and the wait between attempts ends when ctx does.
//
// With wantAnswer set and a sink that gives answers, the answer is returned,
// capped by hermod.CapAnswer. Otherwise the plain Write runs, so asking costs
// nothing for a sink with nothing to say.
func (e *Engine) WriteInline(ctx context.Context, i int, msg hermod.Message, wantAnswer bool) (InlineResult, error) {
	if i < 0 || i >= len(e.sinks) {
		return InlineResult{}, fmt.Errorf("sink %d: no such sink", i)
	}
	snk := e.sinks[i]
	sinkID := e.inlineSinkID(i)
	maxRetries, interval := e.inlineRetries(i)

	var answer map[string]any
	write := func() error {
		var err error
		answer, err = hermod.WriteWithAnswer(ctx, snk, msg, wantAnswer)
		return err
	}

	start := time.Now()
	res := InlineResult{}
	// The sink's breaker covers inline writes as it covers the background
	// ones: open, the sink is not called; each attempt counts toward it.
	sw := e.inlineWriter(i)
	if sw != nil {
		if err := sw.checkCircuitBreaker(); err != nil {
			return res, err
		}
	}
	var err error
	for j := range maxRetries {
		res.Attempts++
		err = e.waitOutBusy(ctx, sinkID, interval, write)
		if err == nil {
			res.Answer = answer
			if sw != nil {
				sw.recordSuccess()
			}
			break
		}
		telemetry.SinkWriteErrors.WithLabelValues(e.workflowID, sinkID).Inc()
		if sw != nil && !errors.Is(err, hermod.ErrPermanent) && ctx.Err() == nil {
			// A refusal is about the message, not the sink (see writeToSink).
			sw.recordFailure()
		}
		if errors.Is(err, hermod.ErrPermanent) || ctx.Err() != nil || j == maxRetries-1 {
			break
		}
		e.logger.Warn("Sink write error, retrying",
			"workflow_id", e.workflowID, "sink_id", sinkID, "attempt", j+1, "error", err)
		if !sleepCtx(ctx, e.retryDelay(i, j, interval)) {
			err = errors.Join(err, ctx.Err())
			break
		}
	}
	res.Duration = time.Since(start)
	return res, err
}

// inlineWriter is sink i's background writer, which holds its circuit
// breaker, or nil before the engine starts.
func (e *Engine) inlineWriter(i int) *sinkWriter {
	writers := e.snapshotSinkWriters()
	if i < len(writers) {
		return writers[i]
	}
	return nil
}

func (e *Engine) inlineSinkID(i int) string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if i < len(e.sinkIDs) {
		return e.sinkIDs[i]
	}
	return fmt.Sprintf("sink-%d", i)
}

// inlineRetries is the attempt count and base interval for sink i: the
// sink's own when set, else the workflow's, as writeToSink reads them.
func (e *Engine) inlineRetries(i int) (int, time.Duration) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	attempts, interval := max(e.config.MaxRetries, 1), e.config.RetryInterval
	if i < len(e.sinkConfigs) {
		if n := e.sinkConfigs[i].MaxRetries; n > 0 {
			attempts = n
		}
		if d := e.sinkConfigs[i].RetryInterval; d > 0 {
			interval = d
		}
	}
	return attempts, interval
}

// sleepCtx waits d, and reports false if ctx ended first.
func sleepCtx(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

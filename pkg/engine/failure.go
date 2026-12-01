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

import "github.com/gsoultan/hermod"

// Failure is one message, or one batch, that a step or a sink failed for
// good: after its retries, whether or not the workflow kept it as a dead
// letter. A message cut off by a stop is not one; it stays on the source.
type Failure struct {
	// NodeID is the workflow node that failed it. Empty for a sink write,
	// which names the sink connection in SinkID instead.
	NodeID string
	SinkID string
	// Message is what failed. The engine reads its id and whether it was
	// traced, then drops it: the observer never sees it, because the message
	// is released as soon as the failing path returns.
	Message   hermod.Message
	MessageID string
	Err       error
	// DeadLettered says the message was kept in the dead letters.
	DeadLettered bool
	// Traced says the message has a run to open.
	Traced bool
	// Count is how many messages this one report stands for: a batch that
	// failed as a whole is one report. Zero means one.
	Count int
}

// FailureObserver hears every failure. It runs on the processing path, so it
// must not block.
type FailureObserver func(Failure)

// SetFailureObserver registers fn to hear every failure. Set before Start.
func (e *Engine) SetFailureObserver(fn FailureObserver) {
	e.onFailure = fn
}

// ReportFailure tells the observer about a failure. A report without an
// error is not one and is dropped.
func (e *Engine) ReportFailure(f Failure) {
	if e == nil || e.onFailure == nil || f.Err == nil {
		return
	}
	if f.Message != nil {
		f.MessageID = f.Message.ID()
		f.Traced = e.WillTrace(f.Message)
		f.Message = nil
	}
	f.Count = max(f.Count, 1)
	e.onFailure(f)
}

// KeepsDeadLetters reports whether a failed message is parked rather than
// left on the source.
func (e *Engine) KeepsDeadLetters() bool {
	return e != nil && e.deadLetterSink != nil
}

// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package storage

import (
	"context"
	"time"
)

// What a workflow does with a message that still fails after its last try.
// The engine has the same three names (pkg/engine/config).
const (
	OnFailureDeadLetter    = "dead_letter"
	OnFailureLeaveOnSource = "leave_on_source"
	OnFailurePause         = "pause"
)

// WorkflowStatusPaused is the status of a workflow paused on a failed
// message. It is not an error: the workflow is healthy and waiting for a
// person.
const WorkflowStatusPaused = "Paused on failure"

// ValidOnFailure reports whether v names a choice, the empty one included.
func ValidOnFailure(v string) bool {
	switch v {
	case "", OnFailureDeadLetter, OnFailureLeaveOnSource, OnFailurePause:
		return true
	}
	return false
}

// FailureMode is what the workflow does with a message that fails for good.
// A workflow saved before the choice existed says it with DeadLetters alone.
func (w Workflow) FailureMode() string {
	if w.OnFailure != "" {
		return w.OnFailure
	}
	if w.DeadLetters {
		return OnFailureDeadLetter
	}
	return OnFailureLeaveOnSource
}

// KeepsFailedMessages reports whether the workflow needs somewhere to park a
// failed message: it parks every one, or, paused, the ones someone skips.
func (w Workflow) KeepsFailedMessages() bool {
	return w.FailureMode() != OnFailureLeaveOnSource
}

// WorkflowHalt is a workflow paused on a message that failed for good: what
// failed, where and why, and, once someone has answered, what they decided.
// The worker running the workflow reports it; the decision travels back to
// that worker through the same record.
type WorkflowHalt struct {
	ID        string    `json:"id"`
	At        time.Time `json:"at"`
	NodeID    string    `json:"node_id,omitempty"`
	SinkID    string    `json:"sink_id,omitempty"`
	Error     string    `json:"error"`
	Attempts  int       `json:"attempts"`
	MessageID string    `json:"message_id,omitempty"`
	Operation string    `json:"operation,omitempty"`
	Table     string    `json:"table,omitempty"`
	Schema    string    `json:"schema,omitempty"`
	Payload   string    `json:"payload,omitempty"`
	Truncated bool      `json:"truncated,omitempty"`
	Editable  bool      `json:"editable,omitempty"`
	Rows      int       `json:"rows,omitempty"`
	// Decision is set when someone answers, and read by the worker that runs
	// the workflow.
	Decision *HaltDecision `json:"decision,omitempty"`
}

// Halt decisions.
const (
	HaltRetry = "retry"
	HaltSkip  = "skip"
)

// HaltDecision answers a WorkflowHalt.
type HaltDecision struct {
	Action string `json:"action"`
	// Payload, when Edited, replaces the message's payload for the retry.
	Payload string    `json:"payload,omitempty"`
	Edited  bool      `json:"edited,omitempty"`
	By      string    `json:"by,omitempty"`
	At      time.Time `json:"at"`
}

// WorkflowHaltStore keeps the pause a workflow is in. It is optional, like
// DeadLetterStore. A save of the workflow itself never touches it, so an
// editor saving a stale copy cannot erase a pause or its answer.
type WorkflowHaltStore interface {
	// SetWorkflowHalt records h as the workflow's pause; nil clears it.
	SetWorkflowHalt(ctx context.Context, workflowID string, h *WorkflowHalt) error
}

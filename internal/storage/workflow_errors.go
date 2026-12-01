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
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// WorkflowError is one problem: messages that failed at one step (or sink) of
// one workflow, for one cause, counted. It is what Activity › Errors lists,
// so that five hundred failed messages read as one line with a count rather
// than five hundred log lines, and so that the failing flows can be found
// without opening each one.
//
// A row is never the only copy of anything: the messages themselves are in
// the dead letters (when the workflow keeps them) and on the runs (when it is
// traced). Losing one costs a summary, never data.
type WorkflowError struct {
	ID         string `json:"id"`
	VHost      string `json:"vhost"`
	WorkflowID string `json:"workflow_id"`
	// NodeID is the step that failed. Empty for a sink write, which names the
	// sink connection in SinkID, and for the workflow itself stopping.
	NodeID string `json:"node_id,omitempty"`
	SinkID string `json:"sink_id,omitempty"`
	// Kind is WorkflowErrorMessages for failing messages, or
	// WorkflowErrorStopped for a workflow that stopped on an error.
	Kind     string `json:"kind"`
	CauseKey string `json:"cause_key"`
	// Headline is the problem in one line: the diagnosis headline when there
	// is one, otherwise the start of the error.
	Headline string `json:"headline"`
	// Error is the latest full error text.
	Error string `json:"error"`
	// Diagnosis is the latest laid-out diagnosis, as JSON, when the failure
	// carried one. Kept as text so storage does not depend on its shape.
	Diagnosis     string    `json:"diagnosis,omitempty"`
	Count         int64     `json:"count"`
	FirstFailedAt time.Time `json:"first_failed_at"`
	LastFailedAt  time.Time `json:"last_failed_at"`
	LastMessageID string    `json:"last_message_id,omitempty"`
	// DeadLettered says the latest failed message was kept in dead letters.
	DeadLettered bool `json:"dead_lettered"`
	// Traced says the latest failed message has a run to open.
	Traced bool `json:"traced"`
	// FixedAt is when someone marked the problem fixed. Zero while it is
	// open. A failure after it opens a new incident (MergeWorkflowError).
	FixedAt time.Time `json:"fixed_at,omitzero"`
	FixedBy string    `json:"fixed_by,omitempty"`
}

const (
	WorkflowErrorMessages = "messages"
	WorkflowErrorStopped  = "stopped"
)

// Bounds on the text a problem carries.
const (
	maxErrorHeadline   = 160
	maxWorkflowErrText = 8 << 10
	maxDiagnosisText   = 64 << 10
)

// ErrWorkflowErrorsUnsupported is returned when the configured backend cannot
// keep problems.
var ErrWorkflowErrorsUnsupported = errors.New("this storage backend cannot keep workflow errors")

// WorkflowErrorFilter narrows a listing. VHosts nil means every vhost.
type WorkflowErrorFilter struct {
	VHosts []string
	// Open limits it to problems nobody marked fixed.
	Open bool
	// Since limits it to problems that failed at or after it. Zero means any.
	Since time.Time
	// WorkflowID limits it to one workflow.
	WorkflowID string
	Limit      int
}

// WorkflowErrorStore keeps problems. It is optional, like DeadLetterStore:
// callers find it with a type assertion.
type WorkflowErrorStore interface {
	// AddWorkflowErrors merges each into its row (MergeWorkflowError),
	// creating the rows that do not exist yet.
	AddWorkflowErrors(ctx context.Context, errs []WorkflowError) error
	GetWorkflowError(ctx context.Context, id string) (WorkflowError, error)
	// ListWorkflowErrors returns the matching problems, latest failure first.
	ListWorkflowErrors(ctx context.Context, f WorkflowErrorFilter) ([]WorkflowError, error)
	// FixWorkflowError marks a problem fixed. ErrNotFound when there is none.
	FixWorkflowError(ctx context.Context, id, by string, at time.Time) error
	// PurgeWorkflowErrors deletes problems whose last failure is before
	// cutoff.
	PurgeWorkflowErrors(ctx context.Context, cutoff time.Time) (int64, error)
}

// WorkflowErrorID names the problem of one cause at one step or sink of one
// workflow. The node and the sink are kept apart in the key: a node and a
// sink connection can share an id.
func WorkflowErrorID(workflowID, nodeID, sinkID, causeKey string) string {
	sum := sha256.Sum256([]byte(workflowID + "\x00" + nodeID + "\x00" + sinkID + "\x00" + causeKey))
	return hex.EncodeToString(sum[:12])
}

var (
	quotedText = regexp.MustCompile(`"[^"]*"|'[^']*'|\x60[^\x60]*\x60`)
	hexOrUUID  = regexp.MustCompile(`\b[0-9a-fA-F]{8,}(-[0-9a-fA-F]{4,})*\b`)
	digitRun   = regexp.MustCompile(`[0-9]+`)
	spaceRun   = regexp.MustCompile(`\s+`)
)

// ErrorCauseKey is what makes two failures the same problem. A diagnosed
// failure is grouped by its kind. Otherwise the error text is used with what
// varies between messages taken out: quoted values, ids and numbers. Errors
// are grouped by their text because that is all a step returns; this is for
// display and counting, never for deciding what to do with a message.
func ErrorCauseKey(diagnosisKind, errText string) string {
	if diagnosisKind != "" {
		return "diagnosis:" + diagnosisKind
	}
	s := quotedText.ReplaceAllString(errText, "…")
	s = hexOrUUID.ReplaceAllString(s, "#")
	s = digitRun.ReplaceAllString(s, "#")
	s = strings.TrimSpace(spaceRun.ReplaceAllString(s, " "))
	return "text:" + truncateRunes(s, 240)
}

// ErrorHeadline is the problem in one line: the diagnosis headline when there
// is one, otherwise the first line of the error, cut to a readable length.
func ErrorHeadline(diagnosisHeadline, errText string) string {
	if h := strings.TrimSpace(diagnosisHeadline); h != "" {
		return truncateRunes(h, maxErrorHeadline)
	}
	line, _, _ := strings.Cut(strings.TrimSpace(errText), "\n")
	return truncateRunes(strings.TrimSpace(line), maxErrorHeadline)
}

// MergeWorkflowError folds add, the failures counted since the last write,
// into cur, the stored row. A problem marked fixed before add's first failure
// starts a new incident; failures from before the fix belong to the fixed one.
func MergeWorkflowError(cur, add WorkflowError) WorkflowError {
	if !cur.FixedAt.IsZero() && add.FirstFailedAt.After(cur.FixedAt) {
		cur.Count = 0
		cur.FirstFailedAt = add.FirstFailedAt
		cur.FixedAt, cur.FixedBy = time.Time{}, ""
	}
	cur.Count += max(add.Count, 1)
	if cur.FirstFailedAt.IsZero() || (!add.FirstFailedAt.IsZero() && add.FirstFailedAt.Before(cur.FirstFailedAt)) {
		cur.FirstFailedAt = add.FirstFailedAt
	}
	if !add.LastFailedAt.Before(cur.LastFailedAt) {
		cur.LastFailedAt = add.LastFailedAt
		cur.Headline, cur.Error, cur.Diagnosis = add.Headline, add.Error, add.Diagnosis
		cur.LastMessageID, cur.DeadLettered, cur.Traced = add.LastMessageID, add.DeadLettered, add.Traced
	}
	if cur.ID == "" {
		cur.ID, cur.VHost, cur.WorkflowID, cur.NodeID, cur.SinkID, cur.Kind, cur.CauseKey =
			add.ID, add.VHost, add.WorkflowID, add.NodeID, add.SinkID, add.Kind, add.CauseKey
	}
	return cur.Bounded()
}

// Bounded is e with its free text cut to the stored limits.
func (e WorkflowError) Bounded() WorkflowError {
	e.Headline = truncateRunes(e.Headline, maxErrorHeadline)
	e.Error = truncateRunes(e.Error, maxWorkflowErrText)
	if len(e.Diagnosis) > maxDiagnosisText {
		e.Diagnosis = "" // a cut JSON document is unreadable; the error text stays
	}
	return e
}

func truncateRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:n])) + "…"
}

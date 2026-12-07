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
	"fmt"
	"time"

	"github.com/gsoultan/hermod/internal/notification"
	"github.com/gsoultan/hermod/internal/storage"
	pkgengine "github.com/gsoultan/hermod/pkg/engine"
)

// haltWriteTimeout bounds a write of a pause to the workflow's record. The
// write runs on the paused path, which a hung store must not hold forever.
const haltWriteTimeout = 10 * time.Second

// watchHalts reports each pause of wf's engine on the workflow's record, so
// the page shows it whichever process runs the workflow, and clears it when
// the pause is answered. A pause left over from an earlier run is cleared
// first: its message is still on the source, and pauses again with a pause of
// its own if it fails again.
func (r *Registry) watchHalts(eng *pkgengine.Engine, wf storage.Workflow) {
	if wf.FailureMode() != storage.OnFailurePause && wf.Halt == nil {
		return
	}
	if wf.Halt != nil {
		r.saveHalt(wf.ID, nil)
	}
	eng.SetHaltObserver(
		func(h pkgengine.Halt) {
			r.saveHalt(wf.ID, storedHalt(h))
			r.broadcastLog(wf.ID, "WARN", fmt.Sprintf(
				"Paused on a failed message: %s. Nothing after it is written until it is retried or skipped.", h.Error))
			r.alertHalt(wf, h)
		},
		func(h pkgengine.Halt, res pkgengine.Resolution) {
			r.saveHalt(wf.ID, nil)
			r.broadcastLog(wf.ID, "INFO", resumeLine(res))
		},
	)
}

func resumeLine(res pkgengine.Resolution) string {
	who := ""
	if res.By != "" {
		who = " by " + res.By
	}
	switch {
	case res.Action == pkgengine.HaltSkip:
		return "Resumed" + who + ": the failed message was skipped and parked in Dead Letters."
	case res.Payload != nil:
		return "Resumed" + who + ": retrying the failed message with an edited payload."
	}
	return "Resumed" + who + ": retrying the failed message."
}

func (r *Registry) saveHalt(workflowID string, h *storage.WorkflowHalt) {
	hs, ok := r.store().(storage.WorkflowHaltStore)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), haltWriteTimeout)
	defer cancel()
	if err := hs.SetWorkflowHalt(ctx, workflowID, h); err != nil && r.logger != nil {
		r.logger.Warn("Registry: recording a workflow's pause failed; the page will not show it",
			"workflow_id", workflowID, "error", err)
	}
}

func (r *Registry) alertHalt(wf storage.Workflow, h pkgengine.Halt) {
	if r.notificationService == nil {
		return
	}
	go r.notificationService.NotifyLevel(context.Background(), notification.LevelWarn,
		"Workflow paused on a failed message",
		fmt.Sprintf("Workflow '%s' (ID: %s) is paused: %s. Nothing after the message is written until someone retries or skips it.",
			wf.Name, wf.ID, h.Error), wf)
}

func storedHalt(h pkgengine.Halt) *storage.WorkflowHalt {
	return &storage.WorkflowHalt{
		ID: h.ID, At: h.At, NodeID: h.NodeID, SinkID: h.SinkID, Error: h.Error, Attempts: h.Attempts,
		MessageID: h.MessageID, Operation: h.Operation, Table: h.Table, Schema: h.Schema,
		Payload: string(h.Payload), Truncated: h.Truncated, Editable: h.Editable, Rows: h.Rows,
	}
}

func resolution(d storage.HaltDecision) pkgengine.Resolution {
	res := pkgengine.Resolution{Action: pkgengine.HaltAction(d.Action), By: d.By}
	if d.Edited {
		res.Payload = []byte(d.Payload)
	}
	return res
}

// ErrUnknownHaltAction answers a decision that is neither a retry nor a skip.
var ErrUnknownHaltAction = errors.New("unknown decision")

// ResolveHalt answers the pause haltID of workflow workflowID. An engine in
// this process is answered at once; for one running elsewhere the answer is
// kept on the workflow's record, and the process running it applies it on its
// next sync (ApplyHaltDecision).
func (r *Registry) ResolveHalt(ctx context.Context, workflowID, haltID string, d storage.HaltDecision) error {
	switch d.Action {
	case storage.HaltRetry, storage.HaltSkip:
	default:
		return fmt.Errorf("%w %q: use %q or %q", ErrUnknownHaltAction, d.Action, storage.HaltRetry, storage.HaltSkip)
	}
	if eng, ok := r.GetEngine(workflowID); ok {
		return eng.Resolve(haltID, resolution(d))
	}
	return r.keepHaltDecision(ctx, workflowID, haltID, d)
}

func (r *Registry) keepHaltDecision(ctx context.Context, workflowID, haltID string, d storage.HaltDecision) error {
	hs, ok := r.store().(storage.WorkflowHaltStore)
	if !ok {
		return pkgengine.ErrNoSuchHalt
	}
	wf, err := r.store().GetWorkflow(ctx, workflowID)
	if err != nil {
		return err
	}
	switch {
	case wf.Halt == nil || wf.Halt.ID != haltID:
		return pkgengine.ErrNoSuchHalt
	case wf.Halt.Decision != nil:
		return pkgengine.ErrHaltDecided
	case d.Edited && !wf.Halt.Editable:
		return pkgengine.ErrHaltNotEditable
	}
	if d.At.IsZero() {
		d.At = time.Now().UTC()
	}
	h := *wf.Halt
	h.Decision = &d
	return hs.SetWorkflowHalt(ctx, workflowID, &h)
}

// ApplyHaltDecision applies an answer kept on wf's record to the engine
// running wf here. It reports whether one was applied.
func (r *Registry) ApplyHaltDecision(wf storage.Workflow) bool {
	if wf.Halt == nil || wf.Halt.Decision == nil {
		return false
	}
	eng, ok := r.GetEngine(wf.ID)
	if !ok {
		return false
	}
	if err := eng.Resolve(wf.Halt.ID, resolution(*wf.Halt.Decision)); err != nil {
		return false
	}
	return true
}

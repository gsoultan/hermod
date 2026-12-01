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
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/notification"
	"github.com/gsoultan/hermod/internal/storage"
	pkgengine "github.com/gsoultan/hermod/pkg/engine"
)

// Activity › Errors: every failure counted into a problem per workflow, step
// and cause, written a few seconds at a time, with one alert per problem.
//
// Before this, a message that failed reached the workflow's log and, when the
// workflow kept them, the dead letters, and was summed nowhere. Finding out
// which flows were failing meant opening each one. Nothing alerted on
// messages failing in a workflow that was still running either: the existing
// alerts cover a workflow that stops, stalls or loses a sink.
const (
	// failureFlushEvery is how often counted failures are written.
	failureFlushEvery = 5 * time.Second
	// failureAlertEvery is the least time between two alerts for one problem
	// that keeps failing.
	failureAlertEvery = 15 * time.Minute
	// failureQuietFor is how long a problem that was alerted on must go
	// without failing before it is reported recovered.
	failureQuietFor = 15 * time.Minute
	// failureRetention is how long a problem is kept after its last failure.
	failureRetention = 30 * 24 * time.Hour
)

// failuresState holds the book; separate from the Registry literal so the
// many tests that build one by hand need not set it.
type failuresState struct {
	once sync.Once
	book *failureBook
}

func (r *Registry) failureBook() *failureBook {
	r.failures.once.Do(func() { r.failures.book = newFailureBook() })
	return r.failures.book
}

func (r *Registry) workflowErrorStore() storage.WorkflowErrorStore {
	es, _ := r.store().(storage.WorkflowErrorStore)
	return es
}

// failureObserver is the engine's failure observer for wf. It only counts.
func (r *Registry) failureObserver(wf storage.Workflow) pkgengine.FailureObserver {
	book := r.failureBook()
	return func(f pkgengine.Failure) {
		book.note(noteFailure(wf, f, time.Now().UTC()))
	}
}

func noteFailure(wf storage.Workflow, f pkgengine.Failure, now time.Time) notedFailure {
	diag := hermod.DiagnosisOf(f.Err)
	var kind, headline, diagJSON, best string
	if diag != nil {
		kind, headline = diag.Kind, diag.Headline
		if b, err := json.Marshal(diag); err == nil {
			diagJSON = string(b)
		}
		best = bestFix(diag)
	}
	errText := f.Err.Error()
	cause := storage.ErrorCauseKey(kind, errText)
	return notedFailure{
		err: storage.WorkflowError{
			ID:    storage.WorkflowErrorID(wf.ID, f.NodeID, f.SinkID, cause),
			VHost: wf.VHost, WorkflowID: wf.ID, NodeID: f.NodeID, SinkID: f.SinkID,
			Kind: storage.WorkflowErrorMessages, CauseKey: cause,
			Headline: storage.ErrorHeadline(headline, errText), Error: errText, Diagnosis: diagJSON,
			Count: int64(max(f.Count, 1)), FirstFailedAt: now, LastFailedAt: now,
			LastMessageID: f.MessageID, DeadLettered: f.DeadLettered, Traced: f.Traced,
		}.Bounded(),
		flow:    workflowName(wf),
		step:    StepName(wf, f.NodeID, f.SinkID),
		bestFix: best,
	}
}

func bestFix(d *hermod.Diagnosis) string {
	for _, s := range d.Steps {
		if s.Best {
			return s.Title
		}
	}
	if len(d.Steps) > 0 {
		return d.Steps[0].Title
	}
	return ""
}

func workflowName(wf storage.Workflow) string {
	if wf.Name != "" {
		return wf.Name
	}
	return wf.ID
}

// StepName is what the editor calls the step: its label, else its id. A sink
// write is named after the sink node that writes to that connection.
func StepName(wf storage.Workflow, nodeID, sinkID string) string {
	for _, n := range wf.Nodes {
		if (nodeID != "" && n.ID == nodeID) || (nodeID == "" && sinkID != "" && n.Type == "sink" && n.RefID == sinkID) {
			if l, ok := n.Config["label"].(string); ok && strings.TrimSpace(l) != "" {
				return l
			}
			return n.ID
		}
	}
	switch {
	case nodeID == "validator":
		return "Schema check"
	case nodeID != "":
		return nodeID
	case sinkID != "":
		return sinkID
	}
	return "Workflow"
}

// recordWorkflowStopped lists a workflow that stopped on an error, so the
// errors page shows it beside the ones still failing. Its alert is the
// existing "Workflow Error"; this adds none.
func (r *Registry) recordWorkflowStopped(ctx context.Context, workflowID, status string) {
	wf := storage.Workflow{ID: workflowID, Name: workflowID}
	if st := r.store(); st != nil {
		if found, err := st.GetWorkflow(ctx, workflowID); err == nil {
			wf = found
		}
	}
	reason := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(status, "error:"), "error"))
	reason = strings.TrimSpace(strings.TrimPrefix(reason, ":"))
	if reason == "" {
		reason = "it reported an error"
	}
	now := time.Now().UTC()
	cause := storage.ErrorCauseKey("stopped", "")
	r.failureBook().note(notedFailure{
		err: storage.WorkflowError{
			ID: storage.WorkflowErrorID(wf.ID, "", "", cause), VHost: wf.VHost, WorkflowID: wf.ID,
			Kind: storage.WorkflowErrorStopped, CauseKey: cause,
			Headline: storage.ErrorHeadline("", "Stopped: "+reason), Error: status,
			Count: 1, FirstFailedAt: now, LastFailedAt: now,
		}.Bounded(),
		flow: workflowName(wf), step: "Workflow",
	})
}

// flushFailures writes what was counted and sends the alerts that are due.
// now is a parameter so the alert windows can be tested.
func (r *Registry) flushFailures(ctx context.Context, now time.Time) {
	book := r.failureBook()
	noted := book.take()
	if len(noted) > 0 {
		es := r.workflowErrorStore()
		if es == nil {
			return // nowhere to keep them, and nothing to link an alert to
		}
		rows := make([]storage.WorkflowError, len(noted))
		for i, n := range noted {
			rows[i] = n.err
		}
		if err := es.AddWorkflowErrors(ctx, rows); err != nil {
			book.putBack(noted)
			if r.logger != nil {
				r.logger.Warn("Could not save the workflow errors; they are kept for the next try", "error", err.Error())
			}
			return
		}
	}
	r.alertFailures(ctx, now, noted)
}

func (r *Registry) alertFailures(ctx context.Context, now time.Time, written []notedFailure) {
	ns := r.notificationService
	if ns == nil {
		return
	}
	failing, recovered := r.failureBook().due(now, written, failureAlertEvery, failureQuietFor)
	alertFailing, alertRecovered := ns.FailureAlerts(ctx)
	if alertFailing {
		for _, n := range failing {
			total := n.err
			if es := r.workflowErrorStore(); es != nil {
				if row, err := es.GetWorkflowError(ctx, n.err.ID); err == nil {
					total = row
				}
			}
			wf := storage.Workflow{ID: n.err.WorkflowID, Name: n.flow}
			ns.NotifyLevel(ctx, notification.LevelError, n.flow+" is failing",
				failingAlertText(total, n, ns.ErrorsLink(ctx, n.err.ID)), wf)
		}
	}
	if alertRecovered {
		for _, a := range recovered {
			wf := storage.Workflow{ID: a.workflowID, Name: a.flow}
			ns.NotifyLevel(ctx, notification.LevelInfo, a.flow+" recovered",
				fmt.Sprintf("Step: %s\nNo failures since %s UTC.", a.step, a.lastFailedAt.UTC().Format("Jan 2 15:04")), wf)
		}
	}
}

func failingAlertText(e storage.WorkflowError, n notedFailure, link string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Step: %s\n%s\n", n.step, e.Headline)
	noun := "messages"
	if e.Count == 1 {
		noun = "message"
	}
	fmt.Fprintf(&b, "%d %s since %s UTC", e.Count, noun, e.FirstFailedAt.UTC().Format("Jan 2 15:04"))
	if e.DeadLettered {
		b.WriteString(", kept in Dead letters")
	}
	b.WriteString(".")
	if n.bestFix != "" {
		fmt.Fprintf(&b, "\nBest fix: %s.", strings.TrimSuffix(n.bestFix, "."))
	}
	if link != "" {
		fmt.Fprintf(&b, "\nOpen in Hermod: %s", link)
	}
	return b.String()
}

// runFailureBook writes counted failures every failureFlushEvery until the
// registry stops, then once more, and purges problems past their retention
// once an hour.
func (r *Registry) runFailureBook() {
	defer func() {
		if p := recover(); p != nil && r.logger != nil {
			r.logger.Error("Registry: workflow error book panicked", "panic", p)
		}
	}()
	ticker := time.NewTicker(failureFlushEvery)
	defer ticker.Stop()
	lastPurge := time.Now()
	for {
		select {
		case <-r.ctx.Done():
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			r.flushFailures(ctx, time.Now())
			cancel()
			return
		case now := <-ticker.C:
			ctx, cancel := context.WithTimeout(r.ctx, 30*time.Second)
			r.flushFailures(ctx, now)
			if now.Sub(lastPurge) >= time.Hour {
				lastPurge = now
				if es := r.workflowErrorStore(); es != nil {
					_, _ = es.PurgeWorkflowErrors(ctx, now.Add(-failureRetention))
				}
			}
			cancel()
		}
	}
}

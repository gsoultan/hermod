// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/engine/registry/interfaces"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/comm/transformer/genai"
)

// decisionApproved is the only verdict that sends anything.
const decisionApproved = "approved"

// maxPendingPicture bounds the picture kept in an approval, which the
// approvals page loads with the list.
const maxPendingPicture = 400_000

// filled is something the robot typed or chose.
type filled struct {
	Field string `json:"field"`
	Value string `json:"value"`
}

// state is a held run, as it waits in an approval. A page cannot be kept open
// for a person who answers tomorrow, so what is kept is how to get back to it:
// the robot starts again and repeats what it did. Secrets are not in it: the
// node's own steps, where they are, are read from the node again.
type state struct {
	// Print is the settings the approval was asked under.
	Print  string `json:"print"`
	Report report `json:"report"`
	// Step is the node's step that submits; steps mode only.
	Step int        `json:"step,omitempty"`
	Goal *goalState `json:"goal,omitempty"`
}

// suspend asks for approval to submit, and takes the message out of the
// pipeline until someone decides.
func (r *run) suspend(ctx context.Context, s step, st state) ([]hermod.Message, string, error) {
	a := action{step: s}
	if r.goal != nil {
		a = r.goal.st.Submit.action()
	} else {
		// Filled in now as well, so that a step that cannot run is found
		// before someone is asked about it.
		var err error
		if a, err = r.resolve(s); err != nil {
			return r.stop(ctx, fmt.Errorf("step %d (%s): %w", r.next(), s.title(), err))
		}
	}
	r.name(ctx, &a)
	title := r.secrets.clean(a.title())
	r.report.add(entry{Step: r.next(), Kind: kindRequested, Action: a.Action, Title: title})
	st.Print, st.Report = r.cfg.print, r.report
	raw, err := json.Marshal(st)
	if err != nil {
		return r.fail(fmt.Errorf("could not keep the run for approval: %w", err))
	}
	store := r.nctx.Storage()
	if store == nil {
		return r.fail(errors.New("no storage, so the approval could never be recorded"))
	}
	r.picture(ctx, "Waiting for approval: "+title)
	r.write(statusWaiting, "")

	data := maps.Clone(r.msg.Data())
	data[stateField] = string(raw)
	data[PendingField] = r.pending(ctx, title, st.Step)
	if err := store.CreateApproval(ctx, storage.Approval{
		ID:         uuid.New().String(),
		WorkflowID: r.workflowID,
		NodeID:     r.node.ID,
		MessageID:  r.msg.ID(),
		Payload:    r.msg.Payload(),
		Metadata:   r.msg.Metadata(),
		Data:       data,
		Status:     "pending",
		CreatedAt:  time.Now(),
	}); err != nil {
		return r.fail(fmt.Errorf("could not record the approval, so nobody could give it: %w", err))
	}
	r.nctx.BroadcastLog(r.workflowID, "INFO",
		fmt.Sprintf("Browser robot %s is waiting for approval to submit: %s", r.node.ID, title), r.msg.ID())
	return nil, "pending", nil
}

// pending is what the person is shown: what will be sent, from where, and the
// page as it is now.
func (r *run) pending(ctx context.Context, title string, at int) map[string]any {
	pending := map[string]any{"action": title, "mode": r.cfg.mode}
	if address, name, err := r.page.Where(ctx); err == nil {
		pending["url"], pending["title"] = r.secrets.clean(bare(address)), r.secrets.clean(name)
	}
	if len(r.filled) > 0 {
		list := make([]any, len(r.filled))
		for i, f := range r.filled {
			list[i] = map[string]any{"field": r.secrets.clean(f.Field), "value": r.secrets.clean(f.Value)}
		}
		pending["filled"] = list
	}
	if r.goal != nil && r.goal.st.Submit.Why != "" {
		pending["reason"] = r.secrets.clean(r.goal.st.Submit.Why)
	}
	if then := r.laterSubmits(at); len(then) > 0 {
		pending["then"] = then
	}
	if r.cfg.shots != shotsNone {
		if img := r.look(ctx); img != "" && len(img) <= maxPendingPicture {
			pending["picture"] = img
		}
	}
	return pending
}

// laterSubmits names the steps after this one that submit as well. One approval
// covers every step that does, so the person is told of each.
func (r *run) laterSubmits(at int) []any {
	if r.goal != nil {
		return nil
	}
	var then []any
	for _, s := range r.cfg.steps[at+1:] {
		if !s.Submit {
			continue
		}
		if a, err := r.resolve(s); err == nil {
			s = a.step
		}
		then = append(then, r.secrets.clean(s.title()))
	}
	return then
}

// ResumeApproval implements interfaces.ApprovalResumer: an approved run starts
// again, repeats its steps and submits; any other decision ends it.
func (n *Node) ResumeApproval(ctx context.Context, nctx interfaces.NodeContext, workflowID string, node *storage.WorkflowNode, msg hermod.Message, app storage.Approval, decision string) ([]hermod.Message, string, error) {
	data := msg.DataRef()
	delete(data, stateField)
	delete(data, PendingField)

	refuse := func(format string, args ...any) ([]hermod.Message, string, error) {
		return []hermod.Message{msg}, "", fmt.Errorf("browser_robot %s: %w", node.ID, fmt.Errorf(format, args...))
	}
	raw, _ := app.Data[stateField].(string)
	var st state
	if raw == "" || json.Unmarshal([]byte(raw), &st) != nil {
		return refuse("approval %s holds no run to go on with", app.ID)
	}
	r, err := n.newRun(nctx, workflowID, node, msg)
	if err != nil {
		return []hermod.Message{msg}, "", err
	}
	text := decision
	if notes := strings.TrimSpace(app.Notes); notes != "" {
		text += ": " + notes
	}
	if decision != decisionApproved {
		r.report = st.Report
		r.restore(st)
		r.report.add(entry{Step: r.next(), Kind: kindDecision, Text: text})
		r.write(statusRejected, "")
		return []hermod.Message{msg}, BranchRejected, nil
	}
	// What was approved is what those settings do. Under others it is not
	// what the person saw.
	if st.Print != r.cfg.print || (r.goal != nil) != (st.Goal != nil) {
		return r.fail(errors.New("the robot was changed after this approval was asked for, so nothing was sent; run the record again to ask anew"))
	}
	r.restore(st)
	r.approved = true
	r.report.add(entry{Step: 1, Kind: kindDecision, Text: text})
	ctx, cancel := context.WithTimeout(genai.WithWorkflow(ctx, workflowID), r.cfg.timeout)
	defer cancel()
	return r.work(ctx)
}

func (r *run) restore(st state) {
	if r.goal != nil && st.Goal != nil {
		r.goal.st = *st.Goal
		r.goal.budget.used = st.Goal.Usage.InputTokens + st.Goal.Usage.OutputTokens
	}
}

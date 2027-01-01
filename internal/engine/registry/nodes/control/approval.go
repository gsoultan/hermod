// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package control

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/engine/registry/interfaces"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/infra/evaluator"
	"github.com/gsoultan/hermod/pkg/infra/sqlutil"
)

func init() {
	interfaces.RegisterNodeExecutor("approval", &ApprovalNode{})
}

// ApprovalNode handles human-in-the-loop approvals.
type ApprovalNode struct{}

// Execute halts the workflow and creates an approval request.
func (n *ApprovalNode) Execute(ctx context.Context, nctx interfaces.NodeContext, workflowID string, node *storage.WorkflowNode, msg hermod.Message) ([]hermod.Message, string, error) {
	// A preview shows that the message stops here and records nothing: a real
	// approval for a sample message could be approved, and the workflow would
	// resume with it into the sinks.
	if sqlutil.Sandboxed(ctx) {
		return nil, "pending", nil
	}

	app := n.createApprovalModel(workflowID, node, msg)

	app.FormDefinition = approvalForm(node.Config, msg)

	// This returns no messages: the message leaves the pipeline and the workflow
	// resumes from the approval record when a human acts on it. With no record
	// there is nothing for anyone to approve and the message is simply gone, so
	// a failure to write it has to surface rather than be discarded.
	store := nctx.Storage()
	if store == nil {
		return nil, "", fmt.Errorf("approval node %s: no storage, so an approval could "+
			"never be recorded or acted on", node.ID)
	}
	if err := store.CreateApproval(ctx, app); err != nil {
		return nil, "", fmt.Errorf("approval node %s: could not record the approval request, "+
			"so nobody could approve it: %w", node.ID, err)
	}

	nctx.BroadcastLog(workflowID, "INFO", "Approval requested at node "+node.ID, msg.ID())

	// Halt the message until approved (no forward routing)
	return nil, "pending", nil
}

// approvalForm is what the person deciding is shown: the node's custom form,
// if it has one, and its brief, a template over the message that says in words
// what is being approved. nil when the node has neither. The configured form
// belongs to the node and every message through it, so it is never written to.
func approvalForm(config map[string]any, msg hermod.Message) map[string]any {
	form, _ := config["form"].(map[string]any)
	tmpl, _ := config["brief"].(string)
	if strings.TrimSpace(tmpl) == "" {
		return form
	}
	brief := strings.TrimSpace(evaluator.ResolveTemplateMsg(tmpl, msg))
	if brief == "" {
		return form
	}
	out := make(map[string]any, len(form)+1)
	maps.Copy(out, form)
	out["brief"] = brief
	return out
}

func (n *ApprovalNode) createApprovalModel(workflowID string, node *storage.WorkflowNode, msg hermod.Message) storage.Approval {
	return storage.Approval{
		ID:         uuid.New().String(),
		WorkflowID: workflowID,
		NodeID:     node.ID,
		MessageID:  msg.ID(),
		Payload:    msg.Payload(),
		Metadata:   msg.Metadata(),
		Data:       msg.Data(),
		Status:     "pending",
		CreatedAt:  time.Now(),
	}
}

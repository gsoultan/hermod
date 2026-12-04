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
	"testing"

	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/infra/sqlutil"
)

// countingApprovals records every approval a node creates.
type countingApprovals struct {
	rejectingStorage
	created int
}

func (c *countingApprovals) CreateApproval(context.Context, storage.Approval) error {
	c.created++
	return nil
}

// TestApprovalRecordsNothingInAPreview. A simulation reaching an approval node
// created a real pending approval for its sample message. Anyone approving it
// resumed the workflow from there, and the made-up record went on to the
// sinks. A preview shows that the message stops here, and records nothing.
func TestApprovalRecordsNothingInAPreview(t *testing.T) {
	store := &countingApprovals{}
	nctx := &storeCtx{store: store}
	node := &storage.WorkflowNode{ID: "ap-3", Type: "approval"}
	sb := sqlutil.NewSandbox(t.Context())
	t.Cleanup(func() { _ = sb.Rollback() })
	ctx := sqlutil.WithSandbox(t.Context(), sb)

	out, status, err := (&ApprovalNode{}).Execute(ctx, nctx, "wf-1", node, controlMessage(t))

	if err != nil {
		t.Fatalf("a previewed approval returned an error: %v", err)
	}
	if store.created != 0 {
		t.Errorf("a preview created %d approval(s); someone could approve a sample record into the sinks", store.created)
	}
	if status != "pending" || len(out) != 0 {
		t.Errorf("status = %q with %d message(s), want pending with none: the preview must still show the message stops here", status, len(out))
	}
}

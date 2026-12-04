// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package core

import (
	"testing"

	"github.com/gsoultan/hermod/pkg/infra/sqlutil"
)

// TestASequentialSinkDoesNotWriteInAPreview. A simulation of a running
// workflow found the live engine's sink through GetSink and wrote the sample
// message to it: pressing Test on a flow with a sequential sink delivered a
// made-up record to the real destination. A preview shows what reaches the
// sink, as it does for every other sink node, and follows the success branch
// a landed write would take; it never writes.
func TestASequentialSinkDoesNotWriteInAPreview(t *testing.T) {
	snk := &countingSink{}
	nctx := &sinkCtx{sink: snk, found: true}
	sb := sqlutil.NewSandbox(t.Context())
	t.Cleanup(func() { _ = sb.Rollback() })
	ctx := sqlutil.WithSandbox(t.Context(), sb)

	out, status, err := (&SinkExecutor{}).Execute(ctx, nctx, "wf-1", sinkNode(true), testMessage(t))

	if err != nil {
		t.Fatalf("a previewed sequential sink returned an error: %v", err)
	}
	if got := snk.writes.Load(); got != 0 {
		t.Errorf("a preview wrote %d time(s) to the live sink; a simulation must change nothing", got)
	}
	if len(out) != 1 {
		t.Errorf("emitted %d message(s), want 1: the preview shows what reaches the sink", len(out))
	}
	if status != "success" {
		t.Errorf("status = %q, want success: an empty branch sends the sample down the error edge too", status)
	}
}

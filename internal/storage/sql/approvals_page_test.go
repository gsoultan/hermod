// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package sql

import (
	"fmt"
	"testing"
	"time"

	"github.com/gsoultan/hermod/internal/storage"
)

// The approvals page asks for page 1, as every list does. Pages were counted
// from 0 here, so page 1 skipped a whole page and whatever was waiting was
// never shown until there was more than one page of it.
func TestListApprovalsCountsPagesFromOne(t *testing.T) {
	s, _ := newTraceStorage(t)
	base := time.Now().UTC().Truncate(time.Second)
	for i := range 3 {
		if err := s.CreateApproval(t.Context(), storage.Approval{
			ID: fmt.Sprintf("a%d", i), WorkflowID: "wf", NodeID: "n", MessageID: "m",
			Status: "pending", CreatedAt: base.Add(time.Duration(i) * time.Minute),
		}); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		page int
		want string
	}{{0, "[a2 a1]"}, {1, "[a2 a1]"}, {2, "[a0]"}} {
		got, total, err := s.ListApprovals(t.Context(), storage.ApprovalFilter{
			CommonFilter: storage.CommonFilter{Page: tc.page, Limit: 2}, Status: "pending",
		})
		if err != nil || total != 3 {
			t.Fatalf("page %d: total = %d, err = %v", tc.page, total, err)
		}
		ids := []string{}
		for _, a := range got {
			ids = append(ids, a.ID)
		}
		if fmt.Sprint(ids) != tc.want {
			t.Errorf("page %d = %v, want %s", tc.page, ids, tc.want)
		}
	}
}

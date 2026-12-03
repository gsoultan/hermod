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
	"testing"

	"github.com/gsoultan/hermod/internal/storage"
)

// A workflow is stored under its name without the spaces around it, whichever
// path writes it: the editor, an import, a promotion or the flow builder.
func TestAWorkflowIsStoredUnderItsTrimmedName(t *testing.T) {
	s, _ := workflowStore(t)
	ctx := t.Context()

	if err := s.CreateWorkflow(ctx, storage.Workflow{ID: "wf-1", Name: " Class To Catalog Synchronisation "}); err != nil {
		t.Fatalf("create: %v", err)
	}
	if got, _ := s.GetWorkflow(ctx, "wf-1"); got.Name != "Class To Catalog Synchronisation" {
		t.Errorf("created as %q, want the name without surrounding spaces", got.Name)
	}

	wf, _ := s.GetWorkflow(ctx, "wf-1")
	wf.Name = "Class To Catalog Sync\t "
	if err := s.UpdateWorkflow(ctx, wf); err != nil {
		t.Fatalf("update: %v", err)
	}
	if got, _ := s.GetWorkflow(ctx, "wf-1"); got.Name != "Class To Catalog Sync" {
		t.Errorf("updated to %q, want the name without surrounding spaces", got.Name)
	}
}

// Names saved before trimming keep their spaces until something rewrites them,
// so a query by name — `WHERE name = 'Class To Catalog Synchronisation'` — found
// nothing for a workflow saved with a space after the last word. Init trims them.
func TestInitTrimsWorkflowNamesSavedWithSpaces(t *testing.T) {
	s, db := workflowStore(t)
	ctx := t.Context()

	if err := s.CreateWorkflow(ctx, storage.Workflow{ID: "wf-old", Name: "placeholder"}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE workflows SET name = ' Class To Catalog Synchronisation ' WHERE id = 'wf-old'"); err != nil {
		t.Fatalf("store the untrimmed name: %v", err)
	}

	if err := s.Init(ctx); err != nil {
		t.Fatalf("re-init: %v", err)
	}

	got, err := s.GetWorkflow(ctx, "wf-old")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Name != "Class To Catalog Synchronisation" {
		t.Errorf("after Init the name is %q, want it without surrounding spaces", got.Name)
	}
}

// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package http

import (
	"net/http"
	"testing"

	"github.com/gsoultan/hermod/internal/environment"
	"github.com/gsoultan/hermod/internal/storage"
)

// A non-admin whose flow's vhost promotes nowhere used to be stuck at "an
// administrator connects it": nothing let them ask one. They may now ask for
// a vhost they work in, and only an administrator may dismiss the request.
func TestAnEditorAsksAnAdministratorToConnectAVHost(t *testing.T) {
	configured(t)
	stg := newInstance(t, "Staging", environment.RoleStaging)
	ctx := t.Context()
	for _, wf := range []storage.Workflow{
		{ID: "wf-mine", Name: "training analysis", VHost: "default"},
		{ID: "wf-theirs", Name: "billing", VHost: "billing"},
	} {
		if err := stg.st.CreateWorkflow(ctx, wf); err != nil {
			t.Fatal(err)
		}
	}
	const route = "/api/environments/connect-requests"

	if got, _ := stg.call(t, "viewer", http.MethodPost, route, map[string]string{"workflow_id": "wf-mine"}); got != http.StatusForbidden {
		t.Fatalf("a viewer asked: %d", got)
	}
	if got, _ := stg.call(t, "editor", http.MethodPost, route, map[string]string{"workflow_id": "wf-theirs"}); got != http.StatusForbidden {
		t.Fatalf("an editor asked for a vhost they cannot use: %d", got)
	}
	var req environment.ConnectRequest
	stg.must(t, http.StatusCreated, "editor", http.MethodPost, route, map[string]string{"workflow_id": "wf-mine"}, &req)
	if req.VHost != "default" || req.RequestedBy != "ada" {
		t.Fatalf("request = %+v", req)
	}
	stg.must(t, http.StatusCreated, "admin", http.MethodPost, route, map[string]string{"workflow_id": "wf-theirs"}, nil)

	var seen []environment.ConnectRequest
	stg.must(t, http.StatusOK, "editor", http.MethodGet, route, nil, &seen)
	if len(seen) != 1 || seen[0].VHost != "default" {
		t.Fatalf("an editor without billing sees %+v", seen)
	}
	stg.must(t, http.StatusOK, "admin", http.MethodGet, route, nil, &seen)
	if len(seen) != 2 {
		t.Fatalf("the administrator sees %+v", seen)
	}

	if got, _ := stg.call(t, "editor", http.MethodDelete, route+"/"+req.ID, nil); got != http.StatusForbidden {
		t.Fatalf("an editor dismissed it: %d", got)
	}
	stg.must(t, http.StatusNoContent, "admin", http.MethodDelete, route+"/"+req.ID, nil, nil)
	if got, _ := stg.call(t, "admin", http.MethodDelete, route+"/"+req.ID, nil); got != http.StatusNotFound {
		t.Fatalf("dismissing it twice: %d", got)
	}
}

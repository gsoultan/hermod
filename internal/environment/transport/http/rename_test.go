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

// A vhost renamed on staging is renamed on production over HTTP, through
// SQL storage's real rename: production's workflow, connections and pairing
// move with it, and the link keeps working.
func TestARenameOnStagingReachesProductionOverHTTP(t *testing.T) {
	configured(t)
	stg := newInstance(t, "Staging", environment.RoleStaging)
	prd := newInstance(t, "Production", environment.RoleProduction)
	ctx := t.Context()
	for _, in := range []*instance{stg, prd} {
		if err := in.st.CreateVHost(ctx, storage.VHost{ID: "vh-sales", Name: "sales"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := prd.st.CreateSource(ctx, storage.Source{ID: "p-orders", Name: "orders-db", Type: "postgres", VHost: "sales"}); err != nil {
		t.Fatal(err)
	}
	if err := prd.st.CreateWorkflow(ctx, storage.Workflow{ID: "wf-live", Name: "live", VHost: "sales", Active: true}); err != nil {
		t.Fatal(err)
	}
	var code struct {
		Code string `json:"code"`
	}
	prd.must(t, http.StatusCreated, "admin", http.MethodPost, "/api/environments/pairing-codes", map[string]string{"vhost": "sales"}, &code)
	var link environment.Link
	stg.must(t, http.StatusCreated, "admin", http.MethodPost, "/api/environments/links",
		map[string]string{"url": prd.srv.URL, "code": code.Code, "self_url": stg.srv.URL, "vhost": "sales"}, &link)

	// Renamed on staging, the way the vhost page does it.
	if err := stg.st.UpdateVHost(ctx, storage.VHost{ID: "vh-sales", Name: "orders"}); err != nil {
		t.Fatal(err)
	}
	if err := stg.svc.VHostRenamed(ctx, "sales", "orders", "root"); err != nil {
		t.Fatal(err)
	}
	stg.must(t, http.StatusOK, "admin", http.MethodPost, "/api/environments/links/"+link.ID+"/rename", nil, &link)
	if link.Rename == nil || link.Rename.Status != environment.RenameWaiting {
		t.Fatalf("link = %+v / %+v, want waiting", link, link.Rename)
	}

	// Production does not let staging decide: a relayed approval is a 403.
	if code, body := stg.call(t, "owner", http.MethodPost, "/api/environments/links/"+link.ID+"/rename", map[string]string{"action": "approve"}); code != http.StatusForbidden {
		t.Fatalf("approve from staging = %d %s, want 403", code, body)
	}
	// Editors read the list; only administrators decide.
	var renames []environment.VHostRename
	prd.must(t, http.StatusOK, "editor", http.MethodGet, "/api/environments/renames", nil, &renames)
	if len(renames) != 1 || renames[0].From != "sales" || renames[0].To != "orders" {
		t.Fatalf("renames = %+v", renames)
	}
	if code, _ := prd.call(t, "editor", http.MethodPost, "/api/environments/renames/"+renames[0].ID+"/approve", nil); code != http.StatusForbidden {
		t.Fatalf("an editor approving = %d, want 403", code)
	}
	// root renamed it on staging, and the default rule wants someone else.
	if code, _ := prd.call(t, "admin", http.MethodPost, "/api/environments/renames/"+renames[0].ID+"/approve", nil); code != http.StatusForbidden {
		t.Fatalf("the sender approving = %d, want 403", code)
	}
	var done environment.VHostRename
	prd.must(t, http.StatusOK, "owner", http.MethodPost, "/api/environments/renames/"+renames[0].ID+"/approve", nil, &done)
	if done.Status != environment.RenameDone || done.Workflows != 1 || done.Running != 1 {
		t.Fatalf("approved = %+v", done)
	}

	if wf, err := prd.st.GetWorkflow(ctx, "wf-live"); err != nil || wf.VHost != "orders" || !wf.Active {
		t.Fatalf("production workflow = %+v, %v", wf, err)
	}
	if src, err := prd.st.GetSource(ctx, "p-orders"); err != nil || src.VHost != "orders" {
		t.Fatalf("production source = %+v, %v", src, err)
	}
	stg.must(t, http.StatusOK, "admin", http.MethodPost, "/api/environments/links/"+link.ID+"/rename", nil, &link)
	if link.Rename == nil || link.Rename.Status != environment.RenameDone || link.TargetVHost != "orders" || link.VHost != "orders" {
		t.Fatalf("link = %+v / %+v", link, link.Rename)
	}
	var info struct {
		Link environment.Link `json:"link"`
	}
	stg.must(t, http.StatusOK, "admin", http.MethodPost, "/api/environments/links/"+link.ID+"/test", nil, &info)
	if !info.Link.Reachable || info.Link.TargetVHost != "orders" {
		t.Fatalf("link test = %+v", info.Link)
	}
}

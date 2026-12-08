// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package environment

import (
	"context"
	"errors"
	"slices"
	"testing"
)

// osirisFlow adds a workflow in Osiris, a vhost nothing promotes from, that
// reads a secret in a step.
func osirisFlow(f *fleet) {
	wf := hrWorkflow("wf-osiris", "training analysis", "s-people")
	wf.VHost = "Osiris"
	wf.Nodes[0].Config["token"] = "{{secret.API_TOKEN}}"
	f.stgStore.saveVersion(wf, "gembit", "first")
}

func everyVHost(string) bool { return true }

// A flow moved to a vhost with no route showed only "nothing is connected"
// in the promote dialog: nothing said which secrets would have to exist on
// the other side once it was connected, so they surprised people later.
func TestAnUnlinkedFlowListsTheSecretsItReads(t *testing.T) {
	f := newFleet(t)
	osirisFlow(f)
	pv, err := f.stg.PreviewRelease(context.Background(), items("wf-osiris"))
	if err != nil {
		t.Fatal(err)
	}
	if len(pv.Unlinked) != 1 || !slices.Equal(pv.Unlinked[0].Secrets, []string{"API_TOKEN"}) {
		t.Fatalf("unlinked = %+v, want the one flow with API_TOKEN", pv.Unlinked)
	}
}

// Only an administrator may connect a vhost, and a non-admin who hit
// "nothing is connected" had no way to ask one: the warning was a dead end.
func TestAnEditorAsksForAVHostToBeConnected(t *testing.T) {
	ctx := context.Background()
	f := newFleet(t)
	osirisFlow(f)

	first, err := f.stg.RequestConnect(ctx, "wf-osiris", "ada", everyVHost)
	if err != nil {
		t.Fatal(err)
	}
	if first.VHost != "Osiris" || first.WorkflowName != "training analysis" || first.RequestedBy != "ada" || first.ID == "" {
		t.Fatalf("request = %+v", first)
	}
	again, err := f.stg.RequestConnect(ctx, "wf-osiris", "bob", everyVHost)
	if err != nil {
		t.Fatal(err)
	}
	if again.ID != first.ID || again.RequestedBy != "ada" {
		t.Fatalf("asking twice for one vhost made a second request: %+v", again)
	}
	reqs, err := f.stg.ConnectRequests(ctx)
	if err != nil || len(reqs) != 1 {
		t.Fatalf("requests = %+v, %v", reqs, err)
	}
	pv, err := f.stg.PreviewRelease(ctx, items("wf-osiris"))
	if err != nil {
		t.Fatal(err)
	}
	if pv.Unlinked[0].Asked == nil || pv.Unlinked[0].Asked.ID != first.ID {
		t.Fatalf("the promote dialog cannot tell it was asked: %+v", pv.Unlinked[0])
	}
}

func TestAskingToConnectIsRefusedWhenItCannotHelp(t *testing.T) {
	ctx := context.Background()
	f := newFleet(t)
	osirisFlow(f)
	for _, c := range []struct {
		name   string
		id     string
		mayUse func(string) bool
		want   error
	}{
		{"its vhost already promotes", "wf-onb", everyVHost, ErrConflict},
		{"no such flow", "wf-nope", everyVHost, ErrNotFound},
		{"a vhost the person may not use", "wf-osiris", func(string) bool { return false }, ErrForbidden},
	} {
		t.Run(c.name, func(t *testing.T) {
			if _, err := f.stg.RequestConnect(ctx, c.id, "ada", c.mayUse); !errors.Is(err, c.want) {
				t.Fatalf("err = %v, want %v", err, c.want)
			}
		})
	}
	if reqs, _ := f.stg.ConnectRequests(ctx); len(reqs) != 0 {
		t.Fatalf("a refused request was kept: %+v", reqs)
	}
}

// Once an administrator connects the vhost, the request has been answered
// and must leave the Approvals page on its own.
func TestConnectingTheVHostAnswersTheRequest(t *testing.T) {
	ctx := context.Background()
	f := newFleet(t)
	osirisFlow(f)
	if _, err := f.stg.RequestConnect(ctx, "wf-osiris", "ada", everyVHost); err != nil {
		t.Fatal(err)
	}
	if _, err := f.stg.AddVHosts(ctx, f.hrLink.ID, []VHostRoute{{VHost: "Osiris"}}, "gembit"); err != nil {
		t.Fatal(err)
	}
	if reqs, err := f.stg.ConnectRequests(ctx); err != nil || len(reqs) != 0 {
		t.Fatalf("requests after connecting = %+v, %v", reqs, err)
	}
}

func TestAnAdministratorDismissesARequest(t *testing.T) {
	ctx := context.Background()
	f := newFleet(t)
	osirisFlow(f)
	req, err := f.stg.RequestConnect(ctx, "wf-osiris", "ada", everyVHost)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.stg.DismissConnectRequest(ctx, req.ID); err != nil {
		t.Fatal(err)
	}
	if reqs, _ := f.stg.ConnectRequests(ctx); len(reqs) != 0 {
		t.Fatalf("dismissed request still listed: %+v", reqs)
	}
	if err := f.stg.DismissConnectRequest(ctx, req.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("dismissing it again: %v, want ErrNotFound", err)
	}
}

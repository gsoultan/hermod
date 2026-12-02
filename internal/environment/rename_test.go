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

	"github.com/gsoultan/hermod/internal/storage"
)

// salesPair is a staging and a production instance whose vhosts are both
// named "sales", linked to each other, with a workflow on staging that
// production has every connection for.
func salesPair(t *testing.T, opts ...PairingOption) (*pair, Link) {
	t.Helper()
	ctx := context.Background()
	p := newPair(t)
	for _, st := range []*memStore{p.stgStore, p.prdStore} {
		if err := st.CreateVHost(ctx, storage.VHost{ID: "vh-sales", Name: "sales"}); err != nil {
			t.Fatal(err)
		}
	}
	p.stgStore.sources["s-orders"] = storage.Source{ID: "s-orders", Name: "orders-db", Type: "postgres", VHost: "sales"}
	p.stgStore.sinks["k-wh"] = storage.Sink{ID: "k-wh", Name: "warehouse", Type: "snowflake", VHost: "sales"}
	p.prdStore.sources["p-orders"] = storage.Source{ID: "p-orders", Name: "orders-db", Type: "postgres", VHost: "sales"}
	p.prdStore.sinks["p-wh"] = storage.Sink{ID: "p-wh", Name: "warehouse", Type: "snowflake", VHost: "sales"}
	p.prdStore.workflows["wf-live"] = storage.Workflow{ID: "wf-live", Name: "already-live", VHost: "sales", Active: true}
	p.stgStore.saveVersion(storage.Workflow{
		ID: "wf-sales", Name: "sales-cdc", VHost: "sales",
		Nodes: []storage.WorkflowNode{
			{ID: "n1", Type: "source", RefID: "s-orders"},
			{ID: "n2", Type: "sink", RefID: "k-wh"},
		},
		Edges: []storage.WorkflowEdge{{ID: "e1", SourceID: "n1", TargetID: "n2"}},
	}, "gembit", "first")
	code, _, err := p.prd.NewPairingCode(ctx, "", "sales", "rina", opts...)
	if err != nil {
		t.Fatal(err)
	}
	l, err := p.stg.LinkWith(ctx, LinkRequest{URL: "https://prod.example.com", Code: code, SelfURL: "https://stg.example.com", VHost: "sales"}, "gembit")
	if err != nil {
		t.Fatalf("LinkWith: %v", err)
	}
	return p, l
}

// renameHere renames a vhost the way the vhost page does: storage moves
// everything, then the environment settings follow.
func renameHere(t *testing.T, s *Service, st *memStore, from, to string) {
	t.Helper()
	ctx := context.Background()
	vhosts, _, _ := st.ListVHosts(ctx, storage.CommonFilter{})
	i := slices.IndexFunc(vhosts, func(v storage.VHost) bool { return v.Name == from })
	if i < 0 {
		t.Fatalf("no vhost %q to rename", from)
	}
	v := vhosts[i]
	v.Name = to
	if err := st.UpdateVHost(ctx, v); err != nil {
		t.Fatal(err)
	}
	if err := s.VHostRenamed(ctx, from, to, "gembit"); err != nil {
		t.Fatalf("VHostRenamed: %v", err)
	}
}

func linkByID(t *testing.T, s *Service, id string) Link {
	t.Helper()
	links, err := s.Links(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(links, func(l Link) bool { return l.ID == id })
	if i < 0 {
		t.Fatalf("no link %s", id)
	}
	return links[i]
}

// noApproval lets production rename sales, the vhost every test here
// renames orders to, without an administrator.
func noApproval(t *testing.T, s *Service) {
	t.Helper()
	r := DefaultRules()
	r.ByVHost = map[string]VHostRules{"sales": {Approval: ApproveNone}}
	if _, err := s.SetRules(context.Background(), r); err != nil {
		t.Fatal(err)
	}
}

func onlyPeer(t *testing.T, s *Service) Peer {
	t.Helper()
	peers, err := s.Peers(context.Background())
	if err != nil || len(peers) != 1 {
		t.Fatalf("peers = %+v, %v", peers, err)
	}
	return peers[0]
}

// Renaming a vhost used to leave the link under the old name, so its
// workflows had nowhere to promote to, and production never heard of it.
func TestRenameFollowsAtOnceWhenTheVHostNeedsNoApproval(t *testing.T) {
	ctx := context.Background()
	p, l := salesPair(t)
	noApproval(t, p.prd)

	renameHere(t, p.stg, p.stgStore, "sales", "orders")
	got := linkByID(t, p.stg, l.ID)
	if got.VHost != "orders" || got.Rename == nil || got.Rename.To != "orders" || got.Rename.Status != RenamePending {
		t.Fatalf("link after renaming here = %+v / %+v", got, got.Rename)
	}

	p.stg.SyncRenames(ctx)

	got = linkByID(t, p.stg, l.ID)
	if got.TargetVHost != "orders" || got.Rename == nil || got.Rename.Status != RenameDone {
		t.Fatalf("link after sync = %+v / %+v", got, got.Rename)
	}
	if p.prdStore.hasVHost("sales") || !p.prdStore.hasVHost("orders") {
		t.Fatalf("production vhosts = %+v", p.prdStore.vhosts)
	}
	if wf := p.prdStore.workflows["wf-live"]; wf.VHost != "orders" || !wf.Active {
		t.Fatalf("production's running workflow = %+v, want it in orders and still active", wf)
	}
	if peer := onlyPeer(t, p.prd); peer.VHost != "orders" {
		t.Fatalf("production's pairing = %+v, want it moved to orders", peer)
	}
	rules, _ := p.prd.Rules(ctx)
	if _, ok := rules.ByVHost["orders"]; !ok || len(rules.ByVHost) != 1 {
		t.Fatalf("production's rules = %+v, want the vhost's rule moved", rules.ByVHost)
	}
	renames, _ := p.prd.Renames(ctx)
	if len(renames) != 1 || renames[0].Status != RenameDone || renames[0].From != "sales" || renames[0].To != "orders" {
		t.Fatalf("production's history = %+v", renames)
	}

	// The link still works: a promotion lands in the renamed vhost.
	sent, err := p.stg.Promote(ctx, l.ID, "wf-sales", "gembit", PromoteOptions{})
	if err != nil {
		t.Fatalf("Promote after the rename: %v", err)
	}
	if sent.Status != StatusDeployed {
		t.Fatalf("sent = %+v", sent)
	}
	if wf := p.prdStore.workflows["wf-sales"]; wf.VHost != "orders" {
		t.Fatalf("promoted workflow landed in %q", wf.VHost)
	}
}

func TestRenameWaitsForAnAdminAndTheSenderCannotApproveIt(t *testing.T) {
	ctx := context.Background()
	p, l := salesPair(t)

	renameHere(t, p.stg, p.stgStore, "sales", "orders")
	p.stg.SyncRenames(ctx)

	if got := linkByID(t, p.stg, l.ID); got.Rename == nil || got.Rename.Status != RenameWaiting || got.TargetVHost != "sales" {
		t.Fatalf("link = %+v / %+v, want it waiting", got, got.Rename)
	}
	if !p.prdStore.hasVHost("sales") {
		t.Fatal("production renamed before anyone approved it")
	}
	renames, _ := p.prd.Renames(ctx)
	if len(renames) != 1 || renames[0].Status != RenameWaiting || renames[0].Sender != "gembit" {
		t.Fatalf("production's renames = %+v", renames)
	}
	// Asking again does not ask twice.
	p.stg.SyncRenames(ctx)
	if renames, _ = p.prd.Renames(ctx); len(renames) != 1 {
		t.Fatalf("asked twice: %+v", renames)
	}

	if _, err := p.prd.ApproveRename(ctx, renames[0].ID, "Gembit"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("the sender approving = %v, want forbidden", err)
	}
	done, err := p.prd.ApproveRename(ctx, renames[0].ID, "rina")
	if err != nil || done.Status != RenameDone || done.DecidedBy != "rina" {
		t.Fatalf("approve = %+v, %v", done, err)
	}
	if !p.prdStore.hasVHost("orders") || p.prdStore.workflows["wf-live"].VHost != "orders" {
		t.Fatal("approving did not rename production's vhost")
	}
	if _, err := p.prd.ApproveRename(ctx, renames[0].ID, "rina"); !errors.Is(err, ErrConflict) {
		t.Fatalf("approving twice = %v, want conflict", err)
	}

	p.stg.SyncRenames(ctx)
	if got := linkByID(t, p.stg, l.ID); got.Rename == nil || got.Rename.Status != RenameDone || got.TargetVHost != "orders" {
		t.Fatalf("link after approval = %+v / %+v", got, got.Rename)
	}
}

func TestADeclinedRenameIsNotSentAgain(t *testing.T) {
	ctx := context.Background()
	p, l := salesPair(t)
	renameHere(t, p.stg, p.stgStore, "sales", "orders")
	p.stg.SyncRenames(ctx)
	renames, _ := p.prd.Renames(ctx)

	if _, err := p.prd.DeclineRename(ctx, renames[0].ID, "rina"); err != nil {
		t.Fatal(err)
	}
	p.stg.SyncRenames(ctx)
	got := linkByID(t, p.stg, l.ID)
	if got.Rename == nil || got.Rename.Status != RenameDeclined || got.TargetVHost != "sales" {
		t.Fatalf("link = %+v / %+v, want declined", got, got.Rename)
	}
	p.stg.SyncRenames(ctx)
	if renames, _ = p.prd.Renames(ctx); len(renames) != 1 || renames[0].Status != RenameDeclined {
		t.Fatalf("production's renames = %+v, want the one declined", renames)
	}
	if !p.prdStore.hasVHost("sales") {
		t.Fatal("a declined rename renamed production")
	}
	// The link still promotes into the name production kept.
	if _, err := p.stg.Promote(ctx, l.ID, "wf-sales", "gembit", PromoteOptions{}); err != nil {
		t.Fatalf("Promote after a declined rename: %v", err)
	}
}

func TestRenameWaitsUntilProductionCanBeReached(t *testing.T) {
	ctx := context.Background()
	p, l := salesPair(t)
	noApproval(t, p.prd)
	p.remote.down = true

	renameHere(t, p.stg, p.stgStore, "sales", "orders")
	p.stg.SyncRenames(ctx)
	got := linkByID(t, p.stg, l.ID)
	if got.Rename == nil || got.Rename.Status != RenamePending || got.Rename.Reason == "" {
		t.Fatalf("link while production is down = %+v / %+v", got, got.Rename)
	}
	if !p.prdStore.hasVHost("sales") {
		t.Fatal("production changed while it was unreachable")
	}

	p.remote.down = false
	if _, err := p.stg.RetryRename(ctx, l.ID); err != nil {
		t.Fatal(err)
	}
	if got = linkByID(t, p.stg, l.ID); got.Rename.Status != RenameDone || !p.prdStore.hasVHost("orders") {
		t.Fatalf("after production came back = %+v / %+v", got, got.Rename)
	}
}

func TestAnOlderProductionLeavesTheRenamePending(t *testing.T) {
	ctx := context.Background()
	p, l := salesPair(t)
	p.remote.old = true
	renameHere(t, p.stg, p.stgStore, "sales", "orders")
	p.stg.SyncRenames(ctx)
	got := linkByID(t, p.stg, l.ID)
	if got.Rename == nil || got.Rename.Status != RenamePending || got.Rename.Reason != renameNeedsUpdate {
		t.Fatalf("link = %+v / %+v", got, got.Rename)
	}
}

func TestProductionKeepsItsNameWhenTheNewOneIsTaken(t *testing.T) {
	ctx := context.Background()
	p, l := salesPair(t)
	noApproval(t, p.prd)
	if err := p.prdStore.CreateVHost(ctx, storage.VHost{ID: "vh-orders", Name: "orders"}); err != nil {
		t.Fatal(err)
	}
	renameHere(t, p.stg, p.stgStore, "sales", "orders")
	p.stg.SyncRenames(ctx)

	got := linkByID(t, p.stg, l.ID)
	if got.Rename == nil || got.Rename.Status != RenameRefused || got.TargetVHost != "sales" {
		t.Fatalf("link = %+v / %+v, want refused", got, got.Rename)
	}
	if !p.prdStore.hasVHost("sales") || p.prdStore.workflows["wf-live"].VHost != "sales" {
		t.Fatal("production renamed into a name in use")
	}
	if peer := onlyPeer(t, p.prd); peer.VHost != "sales" {
		t.Fatalf("pairing = %+v", peer)
	}
}

func TestVHostsNamedDifferentlyOnPurposeAreLeftAlone(t *testing.T) {
	ctx := context.Background()
	p := newPair(t)
	if err := p.stgStore.CreateVHost(ctx, storage.VHost{ID: "vh-hr", Name: "hr"}); err != nil {
		t.Fatal(err)
	}
	code, _, err := p.prd.NewPairingCode(ctx, "", "hr-prod", "rina")
	if err != nil {
		t.Fatal(err)
	}
	l, err := p.stg.LinkWith(ctx, LinkRequest{URL: "https://prod.example.com", Code: code, SelfURL: "https://stg.example.com", VHost: "hr"}, "gembit")
	if err != nil {
		t.Fatal(err)
	}
	renameHere(t, p.stg, p.stgStore, "hr", "people")
	p.stg.SyncRenames(ctx)
	got := linkByID(t, p.stg, l.ID)
	if got.VHost != "people" || got.TargetVHost != "hr-prod" || got.Rename != nil {
		t.Fatalf("link = %+v / %+v, want it moved here only", got, got.Rename)
	}
	if !p.prdStore.hasVHost("hr-prod") {
		t.Fatal("production's differently named vhost changed")
	}
}

func TestOnlyTheLatestNameTravels(t *testing.T) {
	ctx := context.Background()
	p, l := salesPair(t)
	noApproval(t, p.prd)
	p.remote.down = true
	renameHere(t, p.stg, p.stgStore, "sales", "orders")
	p.stg.SyncRenames(ctx)
	renameHere(t, p.stg, p.stgStore, "orders", "shop")
	if got := linkByID(t, p.stg, l.ID); got.Rename == nil || got.Rename.To != "shop" {
		t.Fatalf("link = %+v / %+v", got, got.Rename)
	}
	p.remote.down = false
	p.stg.SyncRenames(ctx)
	if !p.prdStore.hasVHost("shop") || p.prdStore.hasVHost("orders") || p.prdStore.hasVHost("sales") {
		t.Fatalf("production vhosts = %+v, want only shop", p.prdStore.vhosts)
	}
}

func TestRenamingBackBeforeDeliveryCancelsIt(t *testing.T) {
	ctx := context.Background()
	p, l := salesPair(t)
	p.remote.down = true
	renameHere(t, p.stg, p.stgStore, "sales", "orders")
	p.stg.SyncRenames(ctx)
	renameHere(t, p.stg, p.stgStore, "orders", "sales")
	if got := linkByID(t, p.stg, l.ID); got.VHost != "sales" || got.Rename != nil {
		t.Fatalf("link = %+v / %+v, want the rename cancelled", got, got.Rename)
	}
}

func TestRenamingBackWhileWaitingWithdrawsItThere(t *testing.T) {
	ctx := context.Background()
	p, l := salesPair(t)
	renameHere(t, p.stg, p.stgStore, "sales", "orders")
	p.stg.SyncRenames(ctx)
	renameHere(t, p.stg, p.stgStore, "orders", "sales")
	p.stg.SyncRenames(ctx)

	if got := linkByID(t, p.stg, l.ID); got.Rename != nil {
		t.Fatalf("link = %+v / %+v, want nothing pending", got, got.Rename)
	}
	renames, _ := p.prd.Renames(ctx)
	if len(renames) != 1 || renames[0].Status != RenameWithdrawn {
		t.Fatalf("production's renames = %+v, want it withdrawn", renames)
	}
	if _, err := p.prd.ApproveRename(ctx, renames[0].ID, "rina"); !errors.Is(err, ErrConflict) {
		t.Fatalf("approving a withdrawn rename = %v", err)
	}
}

// A promotion waiting for approval when the vhost is renamed used to keep
// the old name in its stored workflow, and would have been created in a
// vhost that no longer existed.
func TestAPromotionWaitingDuringTheRenameLandsUnderTheNewName(t *testing.T) {
	ctx := context.Background()
	p, l := salesPair(t)
	sent, err := p.stg.Promote(ctx, l.ID, "wf-sales", "gembit", PromoteOptions{Start: true})
	if err != nil {
		t.Fatal(err)
	}
	renameHere(t, p.stg, p.stgStore, "sales", "orders")
	p.stg.SyncRenames(ctx)
	renames, _ := p.prd.Renames(ctx)
	if _, err := p.prd.ApproveRename(ctx, renames[0].ID, "rina"); err != nil {
		t.Fatal(err)
	}
	ps, _ := p.prd.Promotions(ctx)
	if len(ps) != 1 || ps[0].VHost != "orders" {
		t.Fatalf("waiting promotion = %+v", ps)
	}
	got, err := p.prd.Approve(ctx, ps[0].ID, "rina")
	if err != nil || got.Status != StatusDeployed {
		t.Fatalf("approve after the rename = %+v, %v (sent %s)", got, err, sent.ID)
	}
	if wf := p.prdStore.workflows["wf-sales"]; wf.VHost != "orders" {
		t.Fatalf("deployed into %q", wf.VHost)
	}
}

// Renaming production's vhost by hand used to leave its pairing and rules
// on the old name, so every promotion into it was refused.
func TestARenameByHandOnProductionKeepsThePairingWorking(t *testing.T) {
	ctx := context.Background()
	p, l := salesPair(t)
	noApproval(t, p.prd)
	renameHere(t, p.prd, p.prdStore, "sales", "orders")

	if peer := onlyPeer(t, p.prd); peer.VHost != "orders" {
		t.Fatalf("pairing = %+v", peer)
	}
	if _, _, err := p.stg.TestLink(ctx, l.ID); err != nil {
		t.Fatal(err)
	}
	if got := linkByID(t, p.stg, l.ID); got.TargetVHost != "orders" {
		t.Fatalf("staging's link shows %q", got.TargetVHost)
	}
	sent, err := p.stg.Promote(ctx, l.ID, "wf-sales", "gembit", PromoteOptions{})
	if err != nil || sent.Status != StatusDeployed {
		t.Fatalf("Promote = %+v, %v", sent, err)
	}
	if wf := p.prdStore.workflows["wf-sales"]; wf.VHost != "orders" {
		t.Fatalf("landed in %q", wf.VHost)
	}
}

func TestTheSenderDecidesOnlyWhenProductionLetsIt(t *testing.T) {
	ctx := context.Background()
	p, l := salesPair(t)
	renameHere(t, p.stg, p.stgStore, "sales", "orders")
	p.stg.SyncRenames(ctx)
	if _, err := p.stg.DecideRename(ctx, l.ID, true, "dana"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("deciding without permission = %v", err)
	}

	q, ql := salesPair(t, AllowDeciding())
	renameHere(t, q.stg, q.stgStore, "sales", "orders")
	q.stg.SyncRenames(ctx)
	if _, err := q.stg.DecideRename(ctx, ql.ID, true, "gembit"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("the sender approving from staging = %v, want forbidden", err)
	}
	got, err := q.stg.DecideRename(ctx, ql.ID, true, "dana")
	if err != nil || got.Rename == nil || got.Rename.Status != RenameDone || got.TargetVHost != "orders" {
		t.Fatalf("approve from staging = %+v / %+v, %v", got, got.Rename, err)
	}
	renames, _ := q.prd.Renames(ctx)
	if renames[0].DecidedBy != "dana (via Staging)" {
		t.Fatalf("recorded as %q", renames[0].DecidedBy)
	}
}

func TestProductionRefusesWhatItMustNotRename(t *testing.T) {
	ctx := context.Background()
	p, _ := salesPair(t)
	peer := onlyPeer(t, p.prd)
	for name, req := range map[string]RenameRequest{
		"another vhost":   {VHost: "billing", To: "x"},
		"a shared name":   {VHost: "sales", To: "default"},
		"a reserved name": {VHost: "sales", To: "all"},
		"a bad name":      {VHost: "sales", To: "no spaces"},
	} {
		res, err := p.prd.PeerRename(ctx, peer, req)
		if err == nil && res.Status != RenameRefused {
			t.Errorf("%s: %+v, want refused", name, res)
		}
	}
	every := peer
	every.VHost = ""
	if res, err := p.prd.PeerRename(ctx, every, RenameRequest{VHost: "sales", To: "orders"}); err == nil && res.Status != RenameRefused {
		t.Errorf("a link for every vhost: %+v, want refused", res)
	}
	if !p.prdStore.hasVHost("sales") {
		t.Fatal("a refused rename changed production")
	}
}

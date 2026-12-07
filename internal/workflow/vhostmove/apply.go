// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package vhostmove

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/gsoultan/hermod/internal/storage"
)

// ErrProblems refuses a plan that still has problems.
var ErrProblems = errors.New("the move cannot be made yet")

// Mover carries out a plan. The order is what keeps a failure harmless:
//
//  1. Apply copies and moves connections and returns the workflow pointed at
//     its new ones. Nothing is deleted. A failure undoes what was done.
//  2. The caller saves the workflow; if that fails it calls Undo.
//  3. Finish deletes the connections replaced by the new vhost's own, each
//     only if, read again now, nothing else uses it. A failed delete is
//     reported, not returned: the workflow is already saved and running.
type Mover struct {
	Store   Store
	Updater Updater
	// NewID names a copy. Required.
	NewID func() string
	// ClosePools, when set, releases the database pools kept for a deleted
	// source, which nothing could reach again.
	ClosePools func(sourceID string)
}

// Done is what Apply did, for Undo and Finish.
type Done struct {
	plan    Plan
	created []key
	moved   []movedFrom
}

type movedFrom struct {
	k     key
	vhost string
}

// Plan is the plan as carried out so far.
func (d *Done) Plan() Plan { return d.plan }

// Apply copies and moves the plan's connections and returns wf pointed at the
// connections it uses now. wf itself is not changed.
func (m Mover) Apply(ctx context.Context, plan Plan, wf storage.Workflow) (storage.Workflow, *Done, error) {
	if len(plan.Problems) > 0 {
		msgs := make([]string, 0, len(plan.Problems))
		for _, p := range plan.Problems {
			msgs = append(msgs, p.Message)
		}
		return wf, nil, fmt.Errorf("%w: %s", ErrProblems, strings.Join(msgs, "; "))
	}
	done := &Done{plan: plan}
	done.plan.Items = make([]Item, len(plan.Items))
	copy(done.plan.Items, plan.Items)
	if !plan.Moving() {
		return wf, done, nil
	}

	for i := range done.plan.Items {
		if err := m.carryOut(ctx, done, &done.plan.Items[i]); err != nil {
			if undoErr := m.Undo(ctx, done); undoErr != nil {
				err = errors.Join(err, fmt.Errorf("undoing the move: %w", undoErr))
			}
			return wf, nil, err
		}
	}
	return repoint(wf, done.plan.Items), done, nil
}

func (m Mover) carryOut(ctx context.Context, done *Done, it *Item) error {
	k := key{it.Kind, it.ID}
	switch it.Action {
	case Copy:
		id, name, err := m.copyConnection(ctx, k, done.plan.To)
		if err != nil {
			return fmt.Errorf("copying %s %q into vhost %q: %w", it.Kind, it.Name, done.plan.To, err)
		}
		done.created = append(done.created, key{it.Kind, id})
		it.NewID, it.NewName = id, name
	case Move:
		was, err := m.setVHost(ctx, k, done.plan.To)
		if err != nil {
			return fmt.Errorf("moving %s %q to vhost %q: %w", it.Kind, it.Name, done.plan.To, err)
		}
		done.moved = append(done.moved, movedFrom{k, was})
	}
	return nil
}

// copyConnection writes a copy of k into vhost under a name no other
// connection of its kind holds: names are unique across every vhost. The copy
// starts with no stream position and no worker.
func (m Mover) copyConnection(ctx context.Context, k key, vhost string) (id, name string, err error) {
	id = m.NewID()
	if k.kind == KindSource {
		src, err := m.Store.GetSource(ctx, k.id)
		if err != nil {
			return "", "", err
		}
		all, _, err := m.Store.ListSources(ctx, storage.CommonFilter{})
		if err != nil {
			return "", "", err
		}
		taken := make(map[string]bool, len(all))
		for _, s := range all {
			taken[s.Name] = true
		}
		src.ID, src.Name, src.VHost = id, freeName(src.Name, vhost, taken), vhost
		src.Config = maps.Clone(src.Config)
		src.State, src.Status, src.WorkerID = nil, "", ""
		src.CreatedAt = time.Time{}
		return id, src.Name, m.Store.CreateSource(ctx, src)
	}
	snk, err := m.Store.GetSink(ctx, k.id)
	if err != nil {
		return "", "", err
	}
	all, _, err := m.Store.ListSinks(ctx, storage.CommonFilter{})
	if err != nil {
		return "", "", err
	}
	taken := make(map[string]bool, len(all))
	for _, s := range all {
		taken[s.Name] = true
	}
	snk.ID, snk.Name, snk.VHost = id, freeName(snk.Name, vhost, taken), vhost
	snk.Config = maps.Clone(snk.Config)
	snk.Status, snk.WorkerID = "", ""
	snk.CreatedAt = time.Time{}
	return id, snk.Name, m.Store.CreateSink(ctx, snk)
}

// freeName is "<name> (<vhost>)", numbered if that is taken too.
func freeName(name, vhost string, taken map[string]bool) string {
	base := fmt.Sprintf("%s (%s)", name, vhost)
	if !taken[base] {
		return base
	}
	for n := 2; ; n++ {
		if c := fmt.Sprintf("%s %d", base, n); !taken[c] {
			return c
		}
	}
}

// setVHost moves k to vhost and returns the vhost it was in.
func (m Mover) setVHost(ctx context.Context, k key, vhost string) (string, error) {
	if k.kind == KindSource {
		src, err := m.Store.GetSource(ctx, k.id)
		if err != nil {
			return "", err
		}
		was := src.VHost
		src.VHost = vhost
		return was, m.Updater.UpdateSource(ctx, src)
	}
	snk, err := m.Store.GetSink(ctx, k.id)
	if err != nil {
		return "", err
	}
	was := snk.VHost
	snk.VHost = vhost
	return was, m.Updater.UpdateSink(ctx, snk)
}

// repoint returns wf with every step naming a copied or replaced connection
// naming its new one. Nodes and their settings are copied, not edited.
func repoint(wf storage.Workflow, items []Item) storage.Workflow {
	to := map[key]string{}
	for _, it := range items {
		switch {
		case it.Action == Copy && it.NewID != "":
			to[key{it.Kind, it.ID}] = it.NewID
		case it.Action == UseExisting && it.Target != nil:
			to[key{it.Kind, it.ID}] = it.Target.ID
		}
	}
	nodes := make([]storage.WorkflowNode, len(wf.Nodes))
	for i, n := range wf.Nodes {
		if n.Type == KindSource || n.Type == KindSink {
			if id, ok := to[key{n.Type, n.RefID}]; ok {
				n.RefID = id
			}
		}
		for _, cfgKey := range storage.NodeConfigSourceKeys {
			ref, ok := n.Config[cfgKey].(string)
			if !ok {
				continue
			}
			if id, ok := to[key{KindSource, strings.TrimSpace(ref)}]; ok {
				n.Config = maps.Clone(n.Config)
				n.Config[cfgKey] = id
			}
		}
		nodes[i] = n
	}
	wf.Nodes = nodes
	return wf
}

// Undo removes the copies Apply made and moves back what it moved.
func (m Mover) Undo(ctx context.Context, done *Done) error {
	if done == nil {
		return nil
	}
	ctx = context.WithoutCancel(ctx)
	var errs []error
	for _, k := range done.created {
		var err error
		if k.kind == KindSource {
			err = m.Store.DeleteSource(ctx, k.id)
		} else {
			err = m.Store.DeleteSink(ctx, k.id)
		}
		if err != nil && !errors.Is(err, storage.ErrNotFound) {
			errs = append(errs, fmt.Errorf("removing copy %s %s: %w", k.kind, k.id, err))
		}
	}
	for _, mv := range done.moved {
		if _, err := m.setVHost(ctx, mv.k, mv.vhost); err != nil {
			errs = append(errs, fmt.Errorf("moving %s %s back to %q: %w", mv.k.kind, mv.k.id, mv.vhost, err))
		}
	}
	done.created, done.moved = nil, nil
	return errors.Join(errs...)
}

// Finish deletes the connections the new vhost's own replaced, each only if
// nothing but the moved workflow used it, read again now. It returns the plan
// as carried out.
func (m Mover) Finish(ctx context.Context, done *Done, workflowID string) Plan {
	if done == nil {
		return Plan{}
	}
	ctx = context.WithoutCancel(ctx)
	var users map[key][]Ref
	for i := range done.plan.Items {
		it := &done.plan.Items[i]
		if it.Action != UseExisting || !it.DeleteOld {
			continue
		}
		if users == nil {
			idx, err := Planner{Store: m.Store}.load(ctx)
			if err != nil {
				it.Note = "The old one was kept: could not check whether anything else uses it (" + err.Error() + ")."
				continue
			}
			users = idx.usersExcept(workflowID, done.plan)
		}
		if u := users[key{it.Kind, it.ID}]; len(u) > 0 {
			it.Note = "The old one was kept: another flow started using it."
			continue
		}
		if err := m.delete(ctx, key{it.Kind, it.ID}); err != nil {
			it.Note = "The old one could not be deleted (" + err.Error() + "); delete it from Connections."
			continue
		}
		it.Deleted = true
	}
	return done.plan
}

func (m Mover) delete(ctx context.Context, k key) error {
	if k.kind == KindSink {
		return m.Store.DeleteSink(ctx, k.id)
	}
	if err := m.Store.DeleteSource(ctx, k.id); err != nil {
		return err
	}
	if m.ClosePools != nil {
		m.ClosePools(k.id)
	}
	return nil
}

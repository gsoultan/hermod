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
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/storage"
)

// Planner decides a move. It writes nothing.
type Planner struct {
	Store   Reader
	Secrets Secrets
	// Vault, when set, lets a move carry the secrets it needs: the plan
	// decides each one (Plan.Secrets), and only a secret nothing answers
	// refuses the move. Without it, any secret the new vhost cannot answer
	// does.
	Vault Vault
}

// NormalizeVHost is the vhost a record is in: an empty one is "default".
func NormalizeVHost(vhost string) string {
	if vhost == "" {
		return "default"
	}
	return vhost
}

// cdcTypes are the source types whose change stream has a server-side
// position (a replication slot, a binlog offset, a resume token) that a second
// record would not share.
var cdcTypes = map[string]bool{
	"postgres": true, "mysql": true, "mariadb": true, "mssql": true, "oracle": true, "db2": true,
	"mongodb": true, "cassandra": true, "scylladb": true, "yugabyte": true, "clickhouse": true,
}

// positionBound reports whether a copy of src, or another record with the same
// settings, would read from a different place than src does.
func positionBound(src storage.Source) bool {
	return len(src.State) > 0 || (cdcTypes[src.Type] && hermod.SourceUsesCDC(src.Config))
}

// linkingTypes hold the ids of other connections in their settings.
var linkingTypes = map[string]bool{"batch_sql": true, "txgroup": true, "failover": true}

type key struct{ kind, id string }

// index is everything a plan reads, loaded once.
type index struct {
	sources   map[string]storage.Source
	sinks     map[string]storage.Sink
	workflows []storage.Workflow
}

func (p Planner) load(ctx context.Context) (*index, error) {
	idx := &index{sources: map[string]storage.Source{}, sinks: map[string]storage.Sink{}}
	srcs, _, err := p.Store.ListSources(ctx, storage.CommonFilter{})
	if err != nil {
		return nil, fmt.Errorf("listing sources: %w", err)
	}
	for _, s := range srcs {
		idx.sources[s.ID] = s
	}
	snks, _, err := p.Store.ListSinks(ctx, storage.CommonFilter{})
	if err != nil {
		return nil, fmt.Errorf("listing sinks: %w", err)
	}
	for _, s := range snks {
		idx.sinks[s.ID] = s
	}
	if idx.workflows, _, err = p.Store.ListWorkflows(ctx, storage.CommonFilter{}); err != nil {
		return nil, fmt.Errorf("listing workflows: %w", err)
	}
	return idx, nil
}

func (idx *index) exists(k key) bool {
	if k.kind == KindSource {
		_, ok := idx.sources[k.id]
		return ok
	}
	_, ok := idx.sinks[k.id]
	return ok
}

func (idx *index) vhostOf(k key) string {
	if k.kind == KindSource {
		return NormalizeVHost(idx.sources[k.id].VHost)
	}
	return NormalizeVHost(idx.sinks[k.id].VHost)
}

// links are the connections k's settings name.
func (idx *index) links(k key) []key {
	var out []key
	add := func(kind, raw string) {
		for part := range strings.SplitSeq(raw, ",") {
			if id := strings.TrimSpace(part); id != "" && id != k.id {
				out = append(out, key{kind, id})
			}
		}
	}
	if k.kind == KindSource {
		if s := idx.sources[k.id]; s.Type == "batch_sql" {
			add(KindSource, s.Config["source_id"])
		}
		return out
	}
	switch s := idx.sinks[k.id]; s.Type {
	case "txgroup":
		add(KindSink, s.Config["members"])
	case "failover":
		add(KindSink, s.Config["primary_id"])
		add(KindSink, s.Config["fallback_ids"])
	}
	return out
}

// refs are the connections a workflow's steps name, in step order, with the
// steps naming each.
func refs(wf storage.Workflow) ([]key, map[key][]string) {
	var order []key
	nodes := map[key][]string{}
	add := func(kind, id, nodeID string) {
		if id == "" || id == "new" {
			return
		}
		k := key{kind, id}
		if _, seen := nodes[k]; !seen {
			order = append(order, k)
		}
		if !slices.Contains(nodes[k], nodeID) {
			nodes[k] = append(nodes[k], nodeID)
		}
	}
	for _, n := range wf.Nodes {
		switch n.Type {
		case KindSource:
			add(KindSource, n.RefID, n.ID)
		case KindSink:
			add(KindSink, n.RefID, n.ID)
		}
		for _, cfgKey := range storage.NodeConfigSourceKeys {
			if id, ok := n.Config[cfgKey].(string); ok {
				add(KindSource, strings.TrimSpace(id), n.ID)
			}
		}
	}
	return order, nodes
}

// closure is every existing connection reachable from start through links,
// in first-seen order.
func (idx *index) closure(start []key) []key {
	seen := map[key]bool{}
	var out []key
	queue := slices.Clone(start)
	for len(queue) > 0 {
		k := queue[0]
		queue = queue[1:]
		if seen[k] || !idx.exists(k) {
			continue
		}
		seen[k] = true
		out = append(out, k)
		queue = append(queue, idx.links(k)...)
	}
	return out
}

// Plan decides what saving wf (already holding its new vhost and its current
// steps) does to the connections it uses from the vhost it is leaving.
func (p Planner) Plan(ctx context.Context, wf storage.Workflow, from string) (Plan, error) {
	plan := Plan{From: NormalizeVHost(from), To: NormalizeVHost(wf.VHost), Items: []Item{}}
	if !plan.Moving() {
		return plan, nil
	}
	idx, err := p.load(ctx)
	if err != nil {
		return plan, err
	}

	direct, nodeIDs := refs(wf)
	mine := idx.closure(direct)
	users := idx.usersExcept(wf.ID, plan)

	for _, group := range idx.components(mine) {
		plan.Items = append(plan.Items, p.decide(ctx, idx, plan, group, users, nodeIDs)...)
	}
	plan.Subflows = idx.subflowCalls(wf, plan)
	if p.Vault == nil {
		plan.Problems = p.problems(ctx, idx, wf, plan)
		return plan, nil
	}
	if plan.Secrets, plan.Problems, err = p.secretPlan(ctx, idx, wf, plan); err != nil {
		return plan, err
	}
	return plan, nil
}

// usersExcept maps each connection to the other workflows that use it,
// through their steps or through a connection that links to it.
func (idx *index) usersExcept(id string, plan Plan) map[key][]Ref {
	users := map[key][]Ref{}
	for _, other := range idx.workflows {
		if other.ID == id {
			continue
		}
		ref := Ref{ID: other.ID, VHost: NormalizeVHost(other.VHost)}
		if ref.VHost == plan.From || ref.VHost == plan.To {
			ref.Name = other.Name
		}
		direct, _ := refs(other)
		for _, k := range idx.closure(direct) {
			users[k] = append(users[k], ref)
		}
	}
	for k := range users {
		slices.SortFunc(users[k], func(a, b Ref) int { return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID)) })
	}
	return users
}

// components splits keys into groups joined by links, keeping first-seen order.
func (idx *index) components(keys []key) [][]key {
	in := map[key]bool{}
	for _, k := range keys {
		in[k] = true
	}
	adj := map[key][]key{}
	for _, k := range keys {
		for _, l := range idx.links(k) {
			if in[l] {
				adj[k] = append(adj[k], l)
				adj[l] = append(adj[l], k)
			}
		}
	}
	done := map[key]bool{}
	var groups [][]key
	for _, k := range keys {
		if done[k] {
			continue
		}
		var group []key
		queue := []key{k}
		done[k] = true
		for len(queue) > 0 {
			c := queue[0]
			queue = queue[1:]
			group = append(group, c)
			for _, n := range adj[c] {
				if !done[n] {
					done[n] = true
					queue = append(queue, n)
				}
			}
		}
		slices.SortStableFunc(group, func(a, b key) int { return cmp.Compare(slices.Index(keys, a), slices.Index(keys, b)) })
		groups = append(groups, group)
	}
	return groups
}

func (idx *index) item(k key, nodeIDs map[key][]string, users map[key][]Ref) Item {
	it := Item{Kind: k.kind, ID: k.id, NodeIDs: nodeIDs[k], UsedBy: users[k]}
	if k.kind == KindSource {
		s := idx.sources[k.id]
		it.Name, it.Type = s.Name, s.Type
	} else {
		s := idx.sinks[k.id]
		it.Name, it.Type = s.Name, s.Type
	}
	return it
}

// decide gives every member of one group of linked connections its action.
// Only members in the vhost being left are part of the move.
func (p Planner) decide(ctx context.Context, idx *index, plan Plan, group []key, users map[key][]Ref, nodeIDs map[key][]string) []Item {
	var leaving []key
	for _, k := range group {
		if idx.vhostOf(k) == plan.From {
			leaving = append(leaving, k)
		}
	}
	if len(leaving) == 0 {
		return nil
	}
	if len(group) > 1 {
		shared := slices.ContainsFunc(leaving, func(k key) bool { return len(users[k]) > 0 })
		out := make([]Item, 0, len(leaving))
		for _, k := range leaving {
			it := idx.item(k, nodeIDs, users)
			it.Action, it.Reason = Move, ReasonUnused
			if shared {
				it.Action, it.Reason = Keep, ReasonLinked
			}
			out = append(out, it)
		}
		return out
	}
	k := leaving[0]
	it := idx.item(k, nodeIDs, users)
	shared := len(users[k]) > 0
	bound := k.kind == KindSource && positionBound(idx.sources[k.id])
	switch {
	case bound && shared:
		it.Action, it.Reason = Keep, ReasonPositionBound
	case bound:
		it.Action, it.Reason = Move, ReasonUnused
	default:
		if target, ok := p.sameIn(ctx, idx, plan, k); ok {
			it.Action, it.Reason, it.Target, it.DeleteOld = UseExisting, ReasonSameConnection, &target, !shared
		} else if shared {
			it.Action, it.Reason = Copy, ReasonUsedElsewhere
		} else {
			it.Action, it.Reason = Move, ReasonUnused
		}
	}
	return []Item{it}
}

type candidate struct {
	ref    Ref
	typ    string
	config map[string]string
}

// sameIn finds a connection in the new vhost that is the same as k: same kind
// and type, and the same settings once each side's references are resolved in
// its own vhost. The same {{secret.DB_HOST}} can name different servers in two
// vhosts, so comparing the text would be wrong both ways.
func (p Planner) sameIn(ctx context.Context, idx *index, plan Plan, k key) (Ref, bool) {
	mine, others := idx.lookalikes(plan.To, k)
	if linkingTypes[mine.typ] || len(others) == 0 {
		return Ref{}, false
	}
	want, ok := p.resolved(ctx, plan.From, mine.config)
	if !ok {
		return Ref{}, false
	}
	slices.SortFunc(others, func(a, b candidate) int {
		return cmp.Or(cmp.Compare(a.ref.Name, b.ref.Name), cmp.Compare(a.ref.ID, b.ref.ID))
	})
	for _, o := range others {
		if got, ok := p.resolved(ctx, plan.To, o.config); ok && maps.Equal(want, got) {
			return o.ref, true
		}
	}
	return Ref{}, false
}

// lookalikes is k itself and the connections in vhost to that could stand in
// for it: same kind and type, neither linking nor holding a position.
func (idx *index) lookalikes(to string, k key) (candidate, []candidate) {
	var others []candidate
	if k.kind == KindSource {
		s := idx.sources[k.id]
		for _, o := range idx.sources {
			if NormalizeVHost(o.VHost) == to && o.Type == s.Type && !linkingTypes[o.Type] && !positionBound(o) {
				others = append(others, candidate{Ref{o.ID, o.Name, to}, o.Type, o.Config})
			}
		}
		return candidate{typ: s.Type, config: s.Config}, others
	}
	s := idx.sinks[k.id]
	for _, o := range idx.sinks {
		if NormalizeVHost(o.VHost) == to && o.Type == s.Type && !linkingTypes[o.Type] {
			others = append(others, candidate{Ref{o.ID, o.Name, to}, o.Type, o.Config})
		}
	}
	return candidate{typ: s.Type, config: s.Config}, others
}

// resolved is config with its references filled in for vhost. Without a
// resolver a setting holding a reference cannot be compared, and is reported
// as not resolvable.
func (p Planner) resolved(ctx context.Context, vhost string, config map[string]string) (map[string]string, bool) {
	if p.Secrets == nil {
		for _, v := range config {
			if strings.Contains(v, "{{") || strings.Contains(v, "secret(") || strings.Contains(v, "env(") {
				return nil, false
			}
		}
		return config, true
	}
	out, err := p.Secrets.ResolveSecrets(ctx, vhost, config)
	if err != nil {
		return nil, false
	}
	return out, true
}

func (idx *index) subflowCalls(wf storage.Workflow, plan Plan) []SubflowCall {
	var out []SubflowCall
	for _, n := range wf.Nodes {
		id, _ := n.Config["subflow_id"].(string)
		if id = strings.TrimSpace(id); id == "" {
			continue
		}
		call := SubflowCall{NodeID: n.ID, SubflowID: id}
		for _, w := range idx.workflows {
			if w.ID != id {
				continue
			}
			call.VHost = NormalizeVHost(w.VHost)
			if call.VHost == plan.From || call.VHost == plan.To {
				call.Name = w.Name
			}
		}
		out = append(out, call)
	}
	return out
}

// problems are what would stop the moved workflow from starting: a connection
// going to the new vhost that reads a secret the new vhost does not have, and
// a step doing the same.
func (p Planner) problems(ctx context.Context, idx *index, wf storage.Workflow, plan Plan) []Problem {
	if p.Secrets == nil {
		return nil
	}
	var out []Problem
	for _, it := range plan.Items {
		if it.Action != Move && it.Action != Copy {
			continue
		}
		cfg := idx.sinks[it.ID].Config
		if it.Kind == KindSource {
			cfg = idx.sources[it.ID].Config
		}
		if _, err := p.Secrets.ResolveSecrets(ctx, plan.To, cfg); err != nil {
			out = append(out, Problem{
				Kind:    ProblemConnectionSecret,
				Subject: it.Name,
				Message: fmt.Sprintf("%s %q reads a secret that vhost %q does not have (%v). Add it under %q's secrets first.", it.Kind, it.Name, plan.To, err, plan.To),
			})
		}
	}
	moved := wf
	moved.VHost = plan.To
	if err := p.Secrets.CheckStepSecrets(ctx, moved); err != nil {
		for line := range strings.SplitSeq(err.Error(), "\n") {
			if line = strings.TrimSpace(line); line != "" {
				out = append(out, Problem{Kind: ProblemStepSecret, Message: line})
			}
		}
	}
	return out
}

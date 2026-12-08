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
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/gsoultan/hermod/internal/storage"
	sec "github.com/gsoultan/hermod/pkg/security/secrets"
)

// mlCallbackSecret is the vhost secret Hermod signs ML job callbacks with
// (ml.CallbackSecretName). Nothing in a vhost's records names it, so it is
// never counted as unused.
const mlCallbackSecret = "ML_CALLBACK_SECRET" //nolint:gosec // G101: the name of a vhost secret, not a credential.

// need is what the moving parts read under one secret name.
type need struct {
	// required: at least one reference has no fallback.
	required bool
	// secret: at least one reference is secret.NAME rather than env.NAME.
	secret bool
	by     []string
}

type needs map[string]*need

func (n needs) add(value, label string) {
	required := sec.RequiredReferences(value)
	for _, ref := range sec.References(value) {
		e := n[ref.Name]
		if e == nil {
			e = &need{}
			n[ref.Name] = e
		}
		e.required = e.required || slices.Contains(required, ref)
		e.secret = e.secret || ref.Kind == "secret"
		if !slices.Contains(e.by, label) {
			e.by = append(e.by, label)
		}
	}
}

// nodeLabel is what the editor shows for a step.
func nodeLabel(n storage.WorkflowNode) string {
	for _, k := range []string{"label", "name"} {
		if v, ok := n.Config[k].(string); ok && strings.TrimSpace(v) != "" {
			return v
		}
	}
	return n.ID
}

// walkStrings calls visit with every string in a step's settings. The
// engine's own caches, under a leading underscore, are not settings.
func walkStrings(v any, visit func(string)) {
	switch x := v.(type) {
	case string:
		visit(x)
	case map[string]any:
		for k, item := range x {
			if !strings.HasPrefix(k, "_") {
				walkStrings(item, visit)
			}
		}
	case []any:
		for _, item := range x {
			walkStrings(item, visit)
		}
	}
}

// movingNeeds are the secrets the workflow will read from the new vhost: in
// its steps, and in the connections that are moved or copied there. A
// connection that stays, or is replaced by the new vhost's own, keeps reading
// its own vhost's secrets.
func (idx *index) movingNeeds(wf storage.Workflow, plan Plan) needs {
	out := needs{}
	for _, n := range wf.Nodes {
		if n.Type == KindSource || n.Type == KindSink {
			continue
		}
		label := nodeLabel(n)
		walkStrings(n.Config, func(v string) { out.add(v, label) })
	}
	for _, it := range plan.Items {
		if it.Action != Move && it.Action != Copy {
			continue
		}
		cfg := idx.sinks[it.ID].Config
		if it.Kind == KindSource {
			cfg = idx.sources[it.ID].Config
		}
		for _, k := range slices.Sorted(maps.Keys(cfg)) {
			out.add(cfg[k], it.Name)
		}
	}
	return out
}

// readerSet maps a secret's name to what reads it.
type readerSet map[string][]string

// add records every secret record names as read by label. A record is read
// whole, not only its settings, so anything that might name a secret keeps
// it: removing one too few is harmless, one too many is not.
func (rs readerSet) add(record any, label string) {
	raw, err := json.Marshal(record)
	if err != nil {
		return
	}
	for _, ref := range sec.References(string(raw)) {
		rs.addName(ref.Name, label)
	}
}

func (rs readerSet) addName(name, label string) {
	if !slices.Contains(rs[name], label) {
		rs[name] = append(rs[name], label)
	}
}

// readers maps each secret name to what reads it in vhost: its workflows but
// skip, its connections but those in gone, its ML models, and Hermod's own
// uses.
func readers(ctx context.Context, store Reader, idx *index, vhost, skip string, gone map[key]bool) (map[string][]string, error) {
	out := readerSet{}
	out.addName(mlCallbackSecret, "ML job callbacks")
	for _, wf := range idx.workflows {
		if wf.ID != skip && NormalizeVHost(wf.VHost) == vhost {
			out.add(wf, wf.Name)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(idx.sources)) {
		if s := idx.sources[id]; NormalizeVHost(s.VHost) == vhost && !gone[key{KindSource, id}] {
			out.add(s.Config, s.Name)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(idx.sinks)) {
		if s := idx.sinks[id]; NormalizeVHost(s.VHost) == vhost && !gone[key{KindSink, id}] {
			out.add(s.Config, s.Name)
		}
	}
	if err := out.addModels(ctx, store, vhost); err != nil {
		return nil, err
	}
	return out, nil
}

// addModels records the token secret each ML model of vhost sends.
func (rs readerSet) addModels(ctx context.Context, store Reader, vhost string) error {
	ml, ok := store.(ModelLister)
	if !ok {
		return nil
	}
	models, err := ml.ListMLModels(ctx, vhost)
	if err != nil {
		return fmt.Errorf("listing the ML models of vhost %q: %w", vhost, err)
	}
	for _, m := range models {
		if m.TokenSecret != "" {
			rs.addName(m.TokenSecret, "ML model "+m.Name)
		}
	}
	return nil
}

// gone are the connections that will not be in the old vhost after the move:
// moved, or replaced and deleted.
func gone(plan Plan) map[key]bool {
	out := map[key]bool{}
	for _, it := range plan.Items {
		if it.Action == Move || (it.Action == UseExisting && it.DeleteOld) {
			out[key{it.Kind, it.ID}] = true
		}
	}
	return out
}

// held reads one secret a vhost holds itself.
func held(ctx context.Context, v Vault, vhost, name string) (string, bool, error) {
	s, err := v.GetVHostSecret(ctx, vhost, name)
	switch {
	case errors.Is(err, storage.ErrNotFound):
		return "", false, nil
	case err != nil:
		return "", false, fmt.Errorf("reading secret %s of vhost %q: %w", name, vhost, err)
	}
	return s.Value, true, nil
}

// global is what the global manager answers for name, which every vhost
// falls back to when it holds none by the name.
func (p Planner) global(ctx context.Context, name string, n *need) (string, bool) {
	if p.Secrets == nil {
		return "", false
	}
	token := "{{env." + name + "}}"
	if n.secret {
		token = "{{secret." + name + "}}"
	}
	out, err := p.Secrets.ResolveSecrets(ctx, "", map[string]string{"v": token})
	if err != nil || out["v"] == "" {
		return "", false
	}
	return out["v"], true
}

// secretPlan decides every secret the moving parts read, and returns the
// problems: secrets nothing answers.
func (p Planner) secretPlan(ctx context.Context, idx *index, wf storage.Workflow, plan Plan) ([]Secret, []Problem, error) {
	want := idx.movingNeeds(wf, plan)
	left, err := readers(ctx, p.Store, idx, plan.From, wf.ID, gone(plan))
	if err != nil {
		return nil, nil, err
	}
	var out []Secret
	var problems []Problem
	for _, name := range slices.Sorted(maps.Keys(want)) {
		s, ok, err := p.decideSecret(ctx, plan, name, want[name], left[name])
		if err != nil {
			return nil, nil, err
		}
		if !ok {
			continue
		}
		if s.Action == SecretMissing {
			problems = append(problems, Problem{
				Kind:    ProblemMissingSecret,
				Subject: name,
				Message: fmt.Sprintf("%s has no value in %s or %s. %s reads it.", name, plan.From, plan.To, strings.Join(s.ReadBy, ", ")),
			})
		}
		out = append(out, s)
	}
	slices.SortStableFunc(out, func(a, b Secret) int { return cmp.Compare(secretRank[a.Action], secretRank[b.Action]) })
	return out, problems, nil
}

// secretRank orders the panel: what stops the save, then what the person
// should look at, then the rest.
var secretRank = map[SecretAction]int{SecretMissing: 0, SecretDiffers: 1, SecretCopy: 2, SecretExists: 3, SecretGlobal: 4}

// decideSecret gives one secret its action. ok is false for a secret that
// needs nothing: no vhost has it, and every reference has a fallback.
func (p Planner) decideSecret(ctx context.Context, plan Plan, name string, n *need, usedBy []string) (Secret, bool, error) {
	s := Secret{Name: name, ReadBy: n.by, UsedBy: usedBy}
	fromVal, fromHas, err := held(ctx, p.Vault, plan.From, name)
	if err != nil {
		return s, false, err
	}
	toVal, toHas, err := held(ctx, p.Vault, plan.To, name)
	if err != nil {
		return s, false, err
	}
	s.RemoveOld = fromHas && len(usedBy) == 0
	switch {
	case toHas:
		was, known := fromVal, fromHas
		if !fromHas {
			was, known = p.global(ctx, name, n)
		}
		s.Action = SecretExists
		if known && was != toVal {
			s.Action = SecretDiffers
		}
	case fromHas:
		s.Action = SecretCopy
	default:
		if _, ok := p.global(ctx, name, n); ok {
			s.Action = SecretGlobal
		} else if n.required {
			s.Action = SecretMissing
		} else {
			return s, false, nil
		}
	}
	return s, true, nil
}

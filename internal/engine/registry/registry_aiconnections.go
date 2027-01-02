// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package registry

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/gsoultan/hermod/internal/aiconnection"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/llm/connect"
	"github.com/gsoultan/hermod/pkg/security/secrets"
)

// AIConnections is the vhosts' saved AI connections and data residency rules
// over whatever storage the registry holds right now: its store when it has a
// database, the control plane's API when it is a worker. It is built once,
// since it caches each vhost's settings, and cmd/hermod installs it with
// genai.SetConnections so that every AI step is held to them.
func (r *Registry) AIConnections() *aiconnection.Service {
	r.aiConnectionsOnce.Do(func() {
		r.aiConnections = aiconnection.NewService(func() any { return r.store() })
	})
	return r.aiConnections
}

// checkAISteps refuses a workflow with an AI step that could never make a
// call: its saved connection does not exist in the vhost, or reads a secret
// the vhost does not have, or its provider is one the vhost's data residency
// rule forbids. Each would otherwise fail once per message.
//
// Settings that cannot be read are not an answer, as for checkStepSecrets:
// the calls themselves are refused until they can be.
func (r *Registry) checkAISteps(ctx context.Context, wf storage.Workflow) error {
	settings, err := r.AIConnections().AISettings(ctx, wf.VHost)
	if err != nil {
		r.Logger().Warn("AI settings could not be read; the workflow's AI steps are not checked before it starts",
			"vhost", wf.VHost, "workflow_id", wf.ID, "error", err)
		return nil
	}
	var errs []error
	for _, p := range aiconnection.CheckWorkflow(settings, wf) {
		errs = append(errs, fmt.Errorf("step %s: %s", p.NodeID, p.Message))
	}
	mgr := r.vhostSecrets()
	for _, name := range aiconnection.Uses(wf) {
		c, ok := settings.Find(name)
		if !ok {
			continue // reported above
		}
		refs := append(secrets.RequiredReferences(c.APIKey), secrets.RequiredReferences(c.AccessKeyID)...)
		if i := slices.IndexFunc(refs, func(ref secrets.Ref) bool { return answersNothing(ctx, mgr, wf.VHost, ref) }); i >= 0 {
			errs = append(errs, fmt.Errorf("AI connection %q reads secret %s, which vhost %q does not have: add it under the vhost's secrets",
				name, refs[i].Name, wf.VHost))
		}
	}
	return errors.Join(errs...)
}

// CheckAIProvider reports whether a feature set up for the whole server may
// send a workflow's data to kind: the workflow's vhost may have a data
// residency rule that forbids it. A workflow that cannot be found belongs to
// no vhost that has one.
func (r *Registry) CheckAIProvider(ctx context.Context, workflowID, kind string) error {
	store := r.store()
	if store == nil {
		return nil
	}
	wf, err := store.GetWorkflow(ctx, workflowID)
	if errors.Is(err, storage.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	settings, err := r.AIConnections().AISettings(ctx, wf.VHost)
	if err != nil {
		return err
	}
	return settings.Residency.Check(connect.Spec{Kind: kind}, "")
}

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

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/aibudget"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/pkg/comm/transformer/genai"
	"github.com/gsoultan/hermod/pkg/comm/transformer/genai/estimate"
	"github.com/gsoultan/hermod/pkg/llm"
)

// AIBudget is the vhosts' AI spending policy over whatever storage the
// registry holds right now: its store when it has a database, the control
// plane's API when it is a worker. It is built once, since it caches each
// vhost's budget, and cmd/hermod installs it with genai.SetBudget so that
// every AI node and the agent are held to it.
func (r *Registry) AIBudget() *aibudget.Service {
	r.aiBudgetOnce.Do(func() {
		var notify aibudget.Notifier
		if r.notificationService != nil {
			notify = r.notificationService
		}
		r.aiBudget = aibudget.NewService(func() any { return r.store() }, notify, registryLogger{r})
	})
	return r.aiBudget
}

// AIEstimate is the size of a call an AI node would make, and what the vhost's
// prices make of it: MinCostMicros for the input alone, MaxCostMicros if the
// answer is as long as the node allows.
type AIEstimate struct {
	estimate.Call
	Priced        bool   `json:"priced"`
	Currency      string `json:"currency,omitempty"`
	MinCostMicros int64  `json:"min_cost_micros"`
	MaxCostMicros int64  `json:"max_cost_micros"`
}

// EstimateAI says what running the named AI node on msg would cost, without
// calling the provider and without writing anything. The node is set up as a
// preview of it is, so the two read the same settings and secrets.
func (r *Registry) EstimateAI(ctx context.Context, nodeType string, config map[string]any, msg hermod.Message) (AIEstimate, error) {
	previewCtx, end := r.previewContext(ctx, ctx)
	defer end()
	config, _, err := r.expandNodeConfig(previewCtx, msg, config)
	if err != nil {
		return AIEstimate{}, err
	}
	call, err := genai.Size(r.withNodeContext(previewCtx), nodeType, config, msg)
	if err != nil {
		return AIEstimate{}, err
	}
	out := AIEstimate{Call: call}
	price := func(output int64) (llm.Cost, error) {
		return r.AIBudget().Estimate(ctx, messageVHost(msg), call.Model, llm.Usage{InputTokens: call.InputTokens, OutputTokens: output})
	}
	low, err := price(0)
	if errors.Is(err, storage.ErrAIBudgetsUnsupported) {
		return out, nil // no prices to be had: the tokens are still worth showing
	}
	if err != nil {
		return AIEstimate{}, err
	}
	high, err := price(call.MaxOutputTokens)
	if err != nil {
		return AIEstimate{}, err
	}
	out.Priced, out.Currency = low.Priced, low.Currency
	if !call.Cached {
		out.MinCostMicros, out.MaxCostMicros = low.Micros, high.Micros
	}
	return out, nil
}

// registryLogger forwards to the registry's logger as it is at the time of
// each line, since SetLogger can replace it after the budget is built.
type registryLogger struct{ r *Registry }

func (l registryLogger) Debug(msg string, kv ...any) { l.r.Logger().Debug(msg, kv...) }
func (l registryLogger) Info(msg string, kv ...any)  { l.r.Logger().Info(msg, kv...) }
func (l registryLogger) Warn(msg string, kv ...any)  { l.r.Logger().Warn(msg, kv...) }
func (l registryLogger) Error(msg string, kv ...any) { l.r.Logger().Error(msg, kv...) }

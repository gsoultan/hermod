// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

// Package genai holds the workflow nodes that call a large language model:
// ai_prompt, ai_extract, ai_summarize, ai_translate and ai_embed. Every call
// goes through pkg/llm, so any provider it supports (Claude, OpenAI, Gemini, DeepSeek, Ollama, ...) works
// in every node.
package genai

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/transformer"
	"github.com/gsoultan/hermod/pkg/comm/transformer/core"
	"github.com/gsoultan/hermod/pkg/comm/transformer/genai/answers"
	"github.com/gsoultan/hermod/pkg/comm/transformer/genai/estimate"
	"github.com/gsoultan/hermod/pkg/comm/transformer/genai/usage"
	"github.com/gsoultan/hermod/pkg/infra/evaluator"
	"github.com/gsoultan/hermod/pkg/llm"
	"github.com/gsoultan/hermod/pkg/llm/connect"
)

// DefaultTimeout bounds one node's call to the model, retries included.
const DefaultTimeout = 60 * time.Second

type observerBox struct{ obs llm.Observer }

var observer atomic.Pointer[observerBox]

// SetObserver receives a record of every model call any AI node makes; the
// registry uses it for metrics and the audit log. nil turns it off.
func SetObserver(obs llm.Observer) {
	if obs == nil {
		observer.Store(nil)
		return
	}
	observer.Store(&observerBox{obs: obs})
}

func observe(ctx context.Context, rec llm.CallRecord) {
	if b := observer.Load(); b != nil {
		b.obs(ctx, rec)
	}
}

type budgetBox struct{ b llm.Budget }

var budget atomic.Pointer[budgetBox]

// SetBudget gates every model call any AI node makes, the agent's included:
// the registry installs the vhost and workflow spending limits here. nil
// turns it off.
func SetBudget(b llm.Budget) {
	if b == nil {
		budget.Store(nil)
		return
	}
	budget.Store(&budgetBox{b: b})
}

// installedBudget is the llm.Budget every cached provider is built with. It
// reads SetBudget's value per call, so a provider cached before the budget was
// installed is gated all the same.
type installedBudget struct{}

func (installedBudget) Allow(ctx context.Context) error {
	if b := budget.Load(); b != nil {
		return b.b.Allow(ctx)
	}
	return nil
}

func (installedBudget) Record(ctx context.Context, rec llm.CallRecord) llm.Cost {
	if b := budget.Load(); b != nil {
		return b.b.Record(ctx, rec)
	}
	return llm.Cost{}
}

// vhostProvider runs every call in the scope of the vhost the engine stamped
// on the message, keeping whatever workflow the caller's context names. The
// vhost comes from hermod.VHostScoped, never from the message's data or
// metadata, so a payload cannot charge its calls to another vhost.
type vhostProvider struct {
	llm.Provider
	vhost string
}

func (v vhostProvider) scope(ctx context.Context) context.Context { return inVHost(ctx, v.vhost) }

// inVHost returns ctx in the scope of vhost, unchanged when vhost is "".
func inVHost(ctx context.Context, vhost string) context.Context {
	if vhost == "" {
		return ctx
	}
	s := llm.ScopeFrom(ctx)
	s.VHost = vhost
	return llm.WithScope(ctx, s)
}

func (v vhostProvider) Chat(ctx context.Context, req llm.ChatRequest) (llm.ChatResponse, error) {
	return v.Provider.Chat(v.scope(ctx), req)
}

func (v vhostProvider) Embed(ctx context.Context, req llm.EmbedRequest) (llm.EmbedResponse, error) {
	e, ok := v.Provider.(llm.Embedder)
	if !ok {
		return llm.EmbedResponse{}, llm.ErrUnsupported
	}
	return e.Embed(v.scope(ctx), req)
}

// messageVHost is the vhost the engine stamped on msg, or "".
func messageVHost(msg hermod.Message) string {
	if scoped, ok := msg.(hermod.VHostScoped); ok && scoped != nil {
		return scoped.VHost()
	}
	return ""
}

// WithWorkflow returns ctx naming the workflow whose node makes the calls in
// it, for the per-workflow spending caps.
func WithWorkflow(ctx context.Context, workflowID string) context.Context {
	s := llm.ScopeFrom(ctx)
	s.WorkflowID = workflowID
	return llm.WithScope(ctx, s)
}

// maxCachedProviders bounds the provider cache. A provider is cheap to
// rebuild; the cache exists so that a connection's concurrency limit is
// shared by every message rather than per message.
const maxCachedProviders = 256

var (
	providersMu sync.Mutex
	providers   = map[string]llm.Provider{}
)

// setting reads one of a node's connection settings, or its fallback's.
func setting(config map[string]any, prefix, key string) string {
	if prefix != "" {
		key = prefix + strings.ToUpper(key[:1]) + key[1:]
	}
	return strings.TrimSpace(core.GetConfigString(config, key))
}

// resolveScoped resolves v for the message's vhost alone; see
// evaluator.ResolveTemplateScoped.
func resolveScoped(v string, msg hermod.Message) string {
	if msg != nil {
		return strings.TrimSpace(evaluator.ResolveTemplateScoped(v, msg))
	}
	return strings.TrimSpace(evaluator.ResolveTemplate(v, nil))
}

// connection reads the connection settings a node holds itself. The base URL and the key
// decide where a credential is sent, so they are resolved for the message's
// vhost only ({{secret("NAME")}} works; row fields render empty).
func connection(config map[string]any, msg hermod.Message, prefix string) connect.Spec {
	get := func(key string) string { return setting(config, prefix, key) }
	scoped := func(key string) string { return resolveScoped(get(key), msg) }
	s := connect.Spec{
		Kind:        get("provider"),
		BaseURL:     scoped("baseUrl"),
		APIKey:      scoped("apiKey"),
		Region:      get("region"),
		Project:     get("project"),
		AccessKeyID: scoped("accessKeyId"),
		AuthHeader:  get("authHeader"),
		JSONMode:    get("jsonMode"),
		Model:       get("model"),
	}
	if n, err := strconv.Atoi(get("maxConcurrency")); err == nil {
		s.MaxConcurrency = n
	}
	return s
}

// connectionSpec is the node's connection with its fallback, if it has one:
// each is a saved connection or one of the node's own, and each has been
// checked against the vhost's data residency rule.
func connectionSpec(config map[string]any, msg hermod.Message) (connect.Spec, error) {
	settings, err := vhostSettings(messageVHost(msg))
	if err != nil {
		return connect.Spec{}, err
	}
	spec, err := resolveSpec(config, msg, "", messageVHost(msg), settings)
	if err != nil {
		return connect.Spec{}, err
	}
	if spec.Kind == "" {
		return connect.Spec{}, errors.New("no AI provider configured")
	}
	fb, err := resolveSpec(config, msg, "fallback", messageVHost(msg), settings)
	if err != nil {
		return connect.Spec{}, fmt.Errorf("fallback: %w", err)
	}
	if fb.Kind != "" {
		spec.Fallbacks = []connect.Spec{fb}
	}
	return spec, nil
}

// ProviderFor returns the provider a node's config names, and the model to
// ask for. A fallback connection is configured with the fallback* keys
// (fallbackProvider, fallbackModel, fallbackApiKey, fallbackBaseUrl).
//
// A node that sets connection (or fallbackConnection) uses the vhost's saved
// connection of that name instead of a provider of its own. Either way, a
// provider the vhost's data residency rule does not allow is refused with a
// *connections.ResidencyError.
//
// Every call through it is checked against, and counted in, the budget
// SetBudget installed, in the scope of msg's vhost.
func ProviderFor(config map[string]any, msg hermod.Message) (llm.Provider, string, error) {
	spec, err := connectionSpec(config, msg)
	if err != nil {
		return nil, "", err
	}
	p, err := cachedProvider(spec)
	if err != nil {
		return nil, "", err
	}
	if vhost := messageVHost(msg); vhost != "" {
		return vhostProvider{Provider: p, vhost: vhost}, spec.Model, nil
	}
	return p, spec.Model, nil
}

// cachedProvider returns the provider for spec, built once and then shared.
func cachedProvider(spec connect.Spec) (llm.Provider, error) {
	key := cacheKey(spec)
	providersMu.Lock()
	defer providersMu.Unlock()
	if p, ok := providers[key]; ok {
		return p, nil
	}
	built, err := connect.Build(spec)
	if err != nil {
		return nil, err
	}
	// The budget sits inside the observer, so a refused call is still
	// counted, under the budget_exceeded outcome.
	p := llm.Chain(built, llm.WithObserver(observe), llm.WithBudget(installedBudget{}))
	if len(providers) >= maxCachedProviders {
		clear(providers)
	}
	providers[key] = p
	return p, nil
}

// cacheKey digests a connection. The key only ever appears hashed.
func cacheKey(s connect.Spec) string {
	h := sha256.New()
	write := func(spec connect.Spec) {
		_, _ = fmt.Fprintf(h, "%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00%d\x00%p\x00",
			spec.Kind, spec.BaseURL, spec.APIKey, spec.Region, spec.Project, spec.AccessKeyID,
			spec.AuthHeader, spec.JSONMode, spec.Model, spec.MaxConcurrency, spec.Slots)
	}
	write(s)
	for _, f := range s.Fallbacks {
		write(f)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// callOptions are the per-call settings every AI node shares.
func callOptions(config map[string]any) (maxTokens int, temperature *float64, timeout time.Duration) {
	maxTokens, _ = strconv.Atoi(core.GetConfigString(config, "maxTokens"))
	if t, err := strconv.ParseFloat(core.GetConfigString(config, "temperature"), 64); err == nil {
		temperature = &t
	}
	timeout = DefaultTimeout
	if d, err := time.ParseDuration(core.GetConfigString(config, "timeout")); err == nil && d > 0 {
		timeout = d
	}
	return maxTokens, temperature, timeout
}

// withOptions fills in what the node's settings say and req leaves open.
func withOptions(config map[string]any, req llm.ChatRequest) llm.ChatRequest {
	maxTokens, temperature, _ := callOptions(config)
	if req.Model == "" {
		req.Model = strings.TrimSpace(core.GetConfigString(config, "model"))
	}
	if req.MaxTokens == 0 {
		req.MaxTokens = maxTokens
	}
	if req.Temperature == nil {
		req.Temperature = temperature
	}
	return req
}

// ask answers req for a node: from the answer cache when the node keeps its
// answers and has been asked the same before, and through call otherwise.
//
// call makes the request and checks the answer. Only an answer it accepts is
// kept, so a node never repeats one it would refuse. The caller reads a kept
// answer exactly as it reads a fresh one.
func ask(ctx context.Context, config map[string]any, msg hermod.Message, req llm.ChatRequest,
	call func(context.Context, llm.ChatRequest) (llm.ChatResponse, error),
) (llm.ChatResponse, error) {
	req = withOptions(config, req)
	c, err := openCache(config, msg, req)
	if err != nil {
		return llm.ChatResponse{}, err
	}
	if size := estimate.From(ctx); size != nil {
		c.size(size, req.Model, llm.EstimateRequestTokens(req))
		if size.MaxOutputTokens = int64(req.MaxTokens); size.MaxOutputTokens == 0 {
			_, n := connect.Defaults(c.kind)
			size.MaxOutputTokens = int64(n)
		}
		return llm.ChatResponse{}, estimate.ErrCaptured
	}
	if kept, ok, err := c.get(ctx, msg); err != nil {
		return llm.ChatResponse{}, err
	} else if ok {
		return llm.ChatResponse{Text: kept.Text, StopReason: llm.StopEnd, Provider: kept.Provider, Model: kept.Model, Cached: true}, nil
	}
	resp, err := call(ctx, req)
	// A cut-off answer is not what was asked for, and a fallback's is what
	// was settled for while the node's own connection was down.
	if err == nil && resp.StopReason == llm.StopEnd && !resp.Fallback {
		c.put(answers.Entry{Text: resp.Text, Provider: resp.Provider, Model: resp.Model})
	}
	return resp, err
}

// kept holds every node's answers; see package answers for the bounds.
var kept = answers.New(10_000, 64<<20)

// nodeCache is the answer cache as one request of one node sees it.
type nodeCache struct {
	on    bool
	key   string
	ttl   time.Duration
	vhost string
	kind  string
	// model is the connection's own, asked for when the node names none.
	model string
}

// openCache reads the node's cache settings, and its connection, for req. The
// key covers all an answer depends on: the vhost, the connection with its
// credential and fallback, and the whole request.
func openCache(config map[string]any, msg hermod.Message, req any) (nodeCache, error) {
	ttl, on, err := answers.Parse(config)
	if err != nil {
		return nodeCache{}, err
	}
	// A connection that cannot be used, or that the vhost's data residency
	// rule no longer allows, is refused here, kept answer or not.
	spec, err := connectionSpec(config, msg)
	if err != nil {
		return nodeCache{}, err
	}
	if _, err := cachedProvider(spec); err != nil {
		return nodeCache{}, err
	}
	c := nodeCache{on: on, ttl: ttl, vhost: messageVHost(msg), kind: spec.Kind, model: spec.Model}
	if !on {
		return c, nil
	}
	body, err := json.Marshal(req)
	if err != nil {
		return nodeCache{}, err
	}
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%q\x00%s\x00%T\x00", c.vhost, cacheKey(spec), req)
	_, _ = h.Write(body)
	c.key = hex.EncodeToString(h.Sum(nil))
	return c, nil
}

// get returns the kept answer, counting it on msg. An answer is given only
// where a call would be allowed: turning AI off, or a spent budget, stops a
// node whether or not it has been asked before.
func (c nodeCache) get(ctx context.Context, msg hermod.Message) (answers.Entry, bool, error) {
	if !c.on {
		return answers.Entry{}, false, nil
	}
	e, ok := kept.Get(c.key)
	if !ok {
		return answers.Entry{}, false, nil
	}
	ctx = inVHost(ctx, c.vhost)
	if err := (installedBudget{}).Allow(ctx); err != nil {
		observe(ctx, llm.CallRecord{Provider: e.Provider, Model: e.Model, Err: err})
		return answers.Entry{}, false, err
	}
	usage.CountHit(msg)
	observe(ctx, llm.CallRecord{Provider: e.Provider, Model: e.Model, Cached: true})
	return e, true, nil
}

func (c nodeCache) put(e answers.Entry) {
	if c.on {
		kept.Put(c.key, e, c.ttl)
	}
}

// size describes the call that is only being sized.
func (c nodeCache) size(out *estimate.Call, model string, tokens int64) {
	if model == "" {
		model = c.model
	}
	if model == "" {
		model, _ = connect.Defaults(c.kind)
	}
	out.Provider, out.Model, out.InputTokens = connect.Normalise(c.kind), model, tokens
	if c.on {
		_, out.Cached = kept.Get(c.key)
	}
}

// Size returns the size of the call the named node would make for msg, without
// making it. It is for the nodes that make one call: an agent's are not known
// until it has run.
func Size(ctx context.Context, node string, config map[string]any, msg hermod.Message) (estimate.Call, error) {
	ctx, size := estimate.Capture(ctx)
	var err error
	switch node {
	case "ai_classify":
		_, err = Classify(ctx, msg, config)
	case "ai_prompt", "ai_extract", "ai_summarize", "ai_translate", "ai_embed":
		t, ok := transformer.Get(node)
		if !ok {
			return estimate.Call{}, estimate.ErrUnsupported
		}
		_, err = t.Transform(ctx, msg, config)
	default:
		return estimate.Call{}, estimate.ErrUnsupported
	}
	if !errors.Is(err, estimate.ErrCaptured) {
		return estimate.Call{}, err
	}
	return *size, nil
}

// chat runs one request for a node, bounded by the node's timeout.
func chat(ctx context.Context, config map[string]any, msg hermod.Message, req llm.ChatRequest) (llm.ChatResponse, error) {
	p, _, err := ProviderFor(config, msg)
	if err != nil {
		return llm.ChatResponse{}, err
	}
	_, _, timeout := callOptions(config)
	req = withOptions(config, req)
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	resp, err := p.Chat(ctx, req)
	usage.Count(msg, resp.Usage, resp.Cost)
	if err != nil {
		return resp, err
	}
	if resp.StopReason == llm.StopRefusal {
		return resp, fmt.Errorf("%s declined to answer", resp.Provider)
	}
	return resp, nil
}

// writeUsage records a call's usage in the field the node names, if any.
func writeUsage(msg hermod.Message, config map[string]any, resp llm.ChatResponse) {
	field := core.GetConfigString(config, "usageField")
	if field == "" {
		return
	}
	out := map[string]any{
		"provider":      resp.Provider,
		"model":         resp.Model,
		"input_tokens":  resp.Usage.InputTokens,
		"output_tokens": resp.Usage.OutputTokens,
		"latency_ms":    resp.Latency.Milliseconds(),
		"cached":        resp.Cached,
	}
	// Left out, rather than zero, when the vhost has no price for the model.
	if resp.Cost.Priced {
		out["cost"] = resp.Cost.Amount()
		out["currency"] = resp.Cost.Currency
	}
	msg.SetData(field, out)
}

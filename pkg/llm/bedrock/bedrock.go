// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

// Package bedrock is the llm adapter for Amazon Bedrock: every chat model it
// hosts (Claude, Nova, Llama, Mistral, ...) through the Converse API, and the
// Titan and Cohere embedding models through InvokeModel.
package bedrock

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/gsoultan/hermod/pkg/llm"
)

const (
	name = "bedrock"
	// DefaultMaxTokens is used when a request leaves MaxTokens at zero.
	DefaultMaxTokens = 8192
	// maxCohereTexts is how many texts one Cohere embedding call may carry.
	maxCohereTexts = 96
)

// Config is one Bedrock endpoint. It authenticates with a Bedrock API key
// (APIKey alone) or an IAM user's access key (AccessKeyID, with its secret
// access key in APIKey). The identity of the machine Hermod runs on is never
// used: it belongs to no particular vhost.
type Config struct {
	// Region is the AWS region called, such as eu-central-1.
	Region string
	// BaseURL overrides the region's public endpoint (a VPC endpoint).
	BaseURL     string
	APIKey      string
	AccessKeyID string
	HTTPClient  *http.Client
}

// Provider is safe for concurrent use.
type Provider struct {
	base    string
	headers map[string]string
	client  *http.Client
	schemas llm.SchemaFallback
}

var (
	_ llm.Provider = (*Provider)(nil)
	_ llm.Embedder = (*Provider)(nil)
)

// regionPattern keeps the region from being anything but one host label.
var regionPattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)+$`)

// New returns a Provider for cfg.
func New(cfg Config) (*Provider, error) {
	if !regionPattern.MatchString(cfg.Region) {
		return nil, fmt.Errorf("bedrock: %q is not an AWS region (use one such as eu-central-1)", cfg.Region)
	}
	if cfg.APIKey == "" {
		return nil, errors.New("bedrock: a Bedrock API key, or an access key ID with its secret access key, is required")
	}
	p := &Provider{base: strings.TrimRight(cfg.BaseURL, "/"), client: cfg.HTTPClient}
	if p.base == "" {
		p.base = "https://bedrock-runtime." + cfg.Region + "." + domain(cfg.Region)
	}
	if p.client == nil {
		p.client = llm.DefaultHTTPClient
	}
	if cfg.AccessKeyID == "" {
		p.headers = map[string]string{"Authorization": "Bearer " + cfg.APIKey}
		return p, nil
	}
	p.client = signingClient(p.client, cfg.Region, cfg.AccessKeyID, cfg.APIKey)
	return p, nil
}

func domain(region string) string {
	if strings.HasPrefix(region, "cn-") {
		return "amazonaws.com.cn"
	}
	return "amazonaws.com"
}

// Name implements llm.Provider.
func (p *Provider) Name() string { return name }

// endpoint escapes the model as the AWS SDKs do, colon included, since the
// signature covers the path exactly as it is sent.
func (p *Provider) endpoint(model, operation string) string {
	return p.base + "/model/" + strings.ReplaceAll(url.PathEscape(model), ":", "%3A") + "/" + operation
}

// Chat implements llm.Provider. Temperature is not sent to Claude: current
// Claude models refuse sampling parameters.
func (p *Provider) Chat(ctx context.Context, req llm.ChatRequest) (llm.ChatResponse, error) {
	if req.Model == "" {
		return llm.ChatResponse{}, llm.ErrRequiresModel(name)
	}
	if len(req.Messages) == 0 {
		return llm.ChatResponse{}, llm.ErrEmptyRequest
	}
	return p.schemas.Chat(ctx, req, p.converse)
}

func (p *Provider) converse(ctx context.Context, req llm.ChatRequest) (llm.ChatResponse, error) {
	body, err := converseBody(req)
	if err != nil {
		return llm.ChatResponse{}, err
	}
	start := time.Now()
	var reply converseReply
	if _, err := llm.PostJSON(ctx, p.client, name, p.endpoint(req.Model, "converse"), p.headers, body, &reply); err != nil {
		return llm.ChatResponse{}, err
	}
	out := reply.response(req.Model)
	out.Latency = time.Since(start)
	return out, nil
}

func converseBody(req llm.ChatRequest) (map[string]any, error) {
	messages := make([]map[string]any, 0, len(req.Messages))
	for _, m := range req.Messages {
		messages = append(messages, toMessage(m))
	}
	inference := map[string]any{"maxTokens": DefaultMaxTokens}
	if req.MaxTokens > 0 {
		inference["maxTokens"] = req.MaxTokens
	}
	if req.Temperature != nil && !strings.Contains(req.Model, "anthropic.claude") {
		inference["temperature"] = *req.Temperature
	}
	body := map[string]any{"messages": messages, "inferenceConfig": inference}
	if req.System != "" {
		body["system"] = []any{text(req.System)}
	}
	if req.ResponseSchema != nil {
		schema, err := json.Marshal(closed(req.ResponseSchema))
		if err != nil {
			return nil, fmt.Errorf("bedrock: encode the response schema: %w", err)
		}
		body["outputConfig"] = map[string]any{"textFormat": map[string]any{
			"type":      "json_schema",
			"structure": map[string]any{"jsonSchema": map[string]any{"name": "answer", "schema": string(schema)}},
		}}
	}
	if len(req.Tools) > 0 {
		tools := make([]any, 0, len(req.Tools))
		for _, t := range req.Tools {
			tools = append(tools, map[string]any{"toolSpec": toolSpec(t)})
		}
		body["toolConfig"] = map[string]any{"tools": tools}
	}
	return body, nil
}

func text(s string) map[string]any { return map[string]any{"text": s} }

func toolSpec(t llm.ToolSpec) map[string]any {
	schema := t.Schema
	if schema == nil {
		schema = map[string]any{"type": "object"}
	}
	spec := map[string]any{"name": t.Name, "inputSchema": map[string]any{"json": schema}}
	if t.Description != "" {
		spec["description"] = t.Description
	}
	return spec
}

// closed returns schema with additionalProperties false on every object that
// does not say, which Bedrock requires. The schema passed in is not modified.
func closed(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := maps.Clone(x)
		for k, item := range x {
			out[k] = closed(item)
		}
		if _, set := x["additionalProperties"]; x["type"] == "object" && !set {
			out["additionalProperties"] = false
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = closed(item)
		}
		return out
	}
	return v
}

func toMessage(m llm.Message) map[string]any {
	content := make([]any, 0, 1+len(m.ToolCalls)+len(m.ToolResults))
	for _, r := range m.ToolResults {
		body := r.Content
		if strings.TrimSpace(body) == "" {
			body = "(no output)" // a blank text block is refused
		}
		result := map[string]any{"toolUseId": r.CallID, "content": []any{text(body)}}
		if r.IsError {
			result["status"] = "error"
		}
		content = append(content, map[string]any{"toolResult": result})
	}
	if m.Text != "" {
		content = append(content, text(m.Text))
	}
	for _, tc := range m.ToolCalls {
		input := tc.Input
		if len(input) == 0 {
			input = json.RawMessage(`{}`)
		}
		content = append(content, map[string]any{"toolUse": map[string]any{"toolUseId": tc.ID, "name": tc.Name, "input": input}})
	}
	return map[string]any{"role": string(m.Role), "content": content}
}

type converseReply struct {
	Output struct {
		Message struct {
			Content []struct {
				Text    string `json:"text"`
				ToolUse *struct {
					ID    string          `json:"toolUseId"`
					Name  string          `json:"name"`
					Input json.RawMessage `json:"input"`
				} `json:"toolUse"`
			} `json:"content"`
		} `json:"message"`
	} `json:"output"`
	StopReason string `json:"stopReason"`
	Usage      struct {
		InputTokens  int64 `json:"inputTokens"`
		OutputTokens int64 `json:"outputTokens"`
	} `json:"usage"`
}

func (r converseReply) response(model string) llm.ChatResponse {
	out := llm.ChatResponse{
		Usage: llm.Usage{InputTokens: r.Usage.InputTokens, OutputTokens: r.Usage.OutputTokens},
		Model: model, Provider: name, StopReason: stopReason(r.StopReason),
	}
	var answer strings.Builder
	for _, block := range r.Output.Message.Content {
		answer.WriteString(block.Text)
		if t := block.ToolUse; t != nil {
			input := t.Input
			if len(input) == 0 {
				input = json.RawMessage(`{}`)
			}
			out.ToolCalls = append(out.ToolCalls, llm.ToolCall{ID: t.ID, Name: t.Name, Input: input})
		}
	}
	out.Text = answer.String()
	return out
}

func stopReason(r string) llm.StopReason {
	switch r {
	case "end_turn", "stop_sequence":
		return llm.StopEnd
	case "tool_use":
		return llm.StopToolUse
	case "max_tokens", "model_context_window_exceeded":
		return llm.StopMaxTokens
	case "guardrail_intervened", "content_filtered", "refusal":
		return llm.StopRefusal
	default:
		return llm.StopOther
	}
}

// Embed implements llm.Embedder for the Titan and Cohere models, whose
// request bodies are their own: Bedrock has no common embedding API.
func (p *Provider) Embed(ctx context.Context, req llm.EmbedRequest) (llm.EmbedResponse, error) {
	switch {
	case req.Model == "":
		return llm.EmbedResponse{}, llm.ErrRequiresModel(name)
	case strings.Contains(req.Model, "amazon.titan-embed"):
		return p.embedTitan(ctx, req)
	case strings.Contains(req.Model, "cohere.embed"):
		return p.embedCohere(ctx, req)
	}
	return llm.EmbedResponse{}, fmt.Errorf("bedrock: %q is not a Titan or Cohere embedding model: %w", req.Model, llm.ErrUnsupported)
}

func (p *Provider) embedTitan(ctx context.Context, req llm.EmbedRequest) (llm.EmbedResponse, error) {
	out := llm.EmbedResponse{Model: req.Model, Vectors: make([][]float32, 0, len(req.Inputs))}
	for _, in := range req.Inputs {
		var reply struct {
			Embedding []float32 `json:"embedding"`
			Tokens    int64     `json:"inputTextTokenCount"`
		}
		if _, err := llm.PostJSON(ctx, p.client, name, p.endpoint(req.Model, "invoke"), p.headers, map[string]any{"inputText": in}, &reply); err != nil {
			return out, err
		}
		out.Vectors = append(out.Vectors, reply.Embedding)
		out.Usage.InputTokens += reply.Tokens
	}
	return out, nil
}

func (p *Provider) embedCohere(ctx context.Context, req llm.EmbedRequest) (llm.EmbedResponse, error) {
	out := llm.EmbedResponse{Model: req.Model, Vectors: make([][]float32, 0, len(req.Inputs))}
	purpose := "search_document"
	if req.Query {
		purpose = "search_query"
	}
	for start := 0; start < len(req.Inputs); start += maxCohereTexts {
		texts := req.Inputs[start:min(start+maxCohereTexts, len(req.Inputs))]
		var reply struct {
			Embeddings json.RawMessage `json:"embeddings"`
		}
		if _, err := llm.PostJSON(ctx, p.client, name, p.endpoint(req.Model, "invoke"), p.headers,
			map[string]any{"texts": texts, "input_type": purpose}, &reply); err != nil {
			return out, err
		}
		vectors, err := cohereVectors(reply.Embeddings)
		if err != nil {
			return out, err
		}
		if len(vectors) != len(texts) {
			return out, fmt.Errorf("bedrock: got %d embeddings for %d inputs", len(vectors), len(texts))
		}
		out.Vectors = append(out.Vectors, vectors...)
	}
	return out, nil
}

// cohereVectors reads the vectors whether they come as a list or by type.
func cohereVectors(raw json.RawMessage) ([][]float32, error) {
	var list [][]float32
	if json.Unmarshal(raw, &list) == nil {
		return list, nil
	}
	var byType struct {
		Float [][]float32 `json:"float"`
	}
	if err := json.Unmarshal(raw, &byType); err != nil {
		return nil, fmt.Errorf("bedrock: decode embeddings: %w", err)
	}
	return byType.Float, nil
}

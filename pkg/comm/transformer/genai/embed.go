// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package genai

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/pkg/comm/transformer"
	"github.com/gsoultan/hermod/pkg/comm/transformer/core"
	"github.com/gsoultan/hermod/pkg/comm/transformer/genai/answers"
	"github.com/gsoultan/hermod/pkg/comm/transformer/genai/estimate"
	"github.com/gsoultan/hermod/pkg/comm/transformer/genai/usage"
	"github.com/gsoultan/hermod/pkg/infra/evaluator"
	"github.com/gsoultan/hermod/pkg/llm"
)

func init() {
	transformer.Register("ai_embed", &EmbedTransformer{})
}

// DefaultEmbeddingField is where ai_embed writes the vector by default.
const DefaultEmbeddingField = "embedding"

// EmbedTransformer writes an embedding vector for one field (inputField) or
// a template (text) into targetField, ready for a pgvector, Pinecone or
// Milvus sink.
type EmbedTransformer struct{}

// Transform implements transformer.Transformer.
func (t *EmbedTransformer) Transform(ctx context.Context, msg hermod.Message, config map[string]any) (hermod.Message, error) {
	if msg == nil {
		return nil, nil
	}
	var text string
	if field := core.GetConfigString(config, "inputField"); field != "" {
		text = fmt.Sprint(msg.Data()[field])
	} else if tmpl := core.GetConfigString(config, "text"); tmpl != "" {
		text = evaluator.ResolveTemplateMsg(tmpl, msg)
	}
	if strings.TrimSpace(text) == "" || text == "<nil>" {
		return nil, errors.New("ai_embed: nothing to embed (set inputField or text)")
	}
	vector, err := EmbedText(ctx, config, msg, text, false)
	if err != nil {
		return nil, fmt.Errorf("ai_embed: %w", err)
	}
	target := core.GetConfigString(config, "targetField")
	if target == "" {
		target = DefaultEmbeddingField
	}
	msg.SetData(target, vector)
	return msg, nil
}

// EmbedText returns the vector of text from the connection config names, or
// from the answer cache when the node keeps its answers. The call, or the hit,
// is counted on msg. query says text is a search rather than a document, which
// some models embed differently.
func EmbedText(ctx context.Context, config map[string]any, msg hermod.Message, text string, query bool) ([]float32, error) {
	p, model, err := ProviderFor(config, msg)
	if err != nil {
		return nil, err
	}
	req := llm.EmbedRequest{Model: model, Inputs: []string{text}, Query: query}
	c, err := openCache(config, msg, req)
	if err != nil {
		return nil, err
	}
	if size := estimate.From(ctx); size != nil {
		c.size(size, model, llm.EstimateTokens(text))
		return nil, estimate.ErrCaptured
	}
	if kept, ok, err := c.get(ctx, msg); err != nil || ok {
		return kept.Vector, err
	}
	e, ok := p.(llm.Embedder)
	if !ok {
		return nil, fmt.Errorf("%s cannot produce embeddings", p.Name())
	}
	_, _, timeout := callOptions(config)
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	resp, err := e.Embed(ctx, req)
	if errors.Is(err, llm.ErrUnsupported) {
		return nil, fmt.Errorf("%s cannot produce embeddings", p.Name())
	}
	usage.Count(msg, resp.Usage, resp.Cost)
	if err != nil {
		return nil, err
	}
	if len(resp.Vectors) != 1 || len(resp.Vectors[0]) == 0 {
		return nil, errors.New("the provider returned no vector")
	}
	c.put(answers.Entry{Vector: resp.Vectors[0], Provider: p.Name(), Model: cmp.Or(resp.Model, model)})
	return resp.Vectors[0], nil
}
